package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Logging, the same for the portal, the agent and the gateway.
//
// Every line is "time=... level=... msg=..." followed by key=value pairs. It
// goes to standard output, which is where a service manager or a container
// engine collects it, and to a file as well when one is named. The file is
// replaced when it reaches ten megabytes and the five before it are kept.
//
// The last few hundred lines are also held in memory at every level, debug
// included, whatever level is being written out. That is what the portal
// shows on its Logs page, and what an agent sends with each report so that
// its recent history can be read in the portal without visiting the machine.

var logLevels = map[string]int{"debug": 0, "info": 1, "warn": 2, "error": 3, "fatal": 4}

var (
	logMu      sync.Mutex
	logMin     = 1
	logQuiet   bool // drops routine lines, for commands whose output is a report
	logOut     *os.File
	logPath    string
	logSize    int64
	logRing    []string
	logNext    int
	logFileMax = int64(10 << 20)
)

const (
	logRingSize = 400

	logFileKeep = 5
)

// logFlags adds the two logging settings to a command's flags. Call the
// function it returns once the flags have been parsed.
func logFlags() func() {
	level := flag.String("log-level", env("LOG_LEVEL", "info"), "how much to log: debug, info, warn or error")
	file := flag.String("log-file", env("LOG_FILE", ""), "also write the log to this file, which is rotated at 10 MB")
	return func() {
		if err := logSetup(*level, *file); err != nil {
			logf("fatal", err.Error())
			os.Exit(1)
		}
	}
}

func logSetup(level, file string) error {
	n, ok := logLevels[strings.ToLower(level)]
	if !ok || n > 3 {
		return fmt.Errorf("log level %q is not one of debug, info, warn, error", level)
	}
	logMu.Lock()
	defer logMu.Unlock()
	logMin = n
	if file == "" {
		return nil
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("cannot open the log file: %w", err)
	}
	if st, err := f.Stat(); err == nil {
		logSize = st.Size()
	}
	logOut, logPath = f, file
	return nil
}

// Anything that could be a credential is cut out of a line before it is
// kept or written anywhere.
var logSecrets = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(bearer\s+)[^\s"]+`),
	regexp.MustCompile(`(?i)(--enrol[ =])[^\s"]+`),
	regexp.MustCompile(`(?i)((?:password|passwd|secret|token|authorization|api[-_]?key)["']?\s*[=:]\s*["']?)[^\s"'&]+`),
	regexp.MustCompile(`(://[^/\s:@"]+:)[^@\s"]+(@)`),
}

func redact(s string) string {
	for i, re := range logSecrets {
		if i == len(logSecrets)-1 {
			s = re.ReplaceAllString(s, "${1}[hidden]${2}")
			continue
		}
		s = re.ReplaceAllString(s, "${1}[hidden]")
	}
	return s
}

// logf writes one line. After the message come pairs of a key and a value:
//
//	logf("warn", "Sign-in refused", "name", name, "from", addr)
func logf(level, msg string, kv ...any) {
	var b strings.Builder
	fmt.Fprintf(&b, "time=%q level=%s msg=%q", time.Now().Format(time.RFC3339), level, redact(msg))
	for i := 0; i+1 < len(kv); i += 2 {
		v := redact(strings.TrimSpace(fmt.Sprint(kv[i+1])))
		if v == "" || strings.ContainsAny(v, " \t\n\"=") {
			fmt.Fprintf(&b, " %v=%q", kv[i], v)
		} else {
			fmt.Fprintf(&b, " %v=%s", kv[i], v)
		}
	}
	line := b.String()

	logMu.Lock()
	defer logMu.Unlock()
	if len(logRing) < logRingSize {
		logRing = append(logRing, line)
	} else {
		logRing[logNext] = line
		logNext = (logNext + 1) % logRingSize
	}
	n := logLevels[level]
	// Quiet drops routine lines unless everything was asked for.
	if n < logMin || (logQuiet && logMin > 0 && n < 3) {
		return
	}
	fmt.Println(line)
	if logOut == nil {
		return
	}
	if logSize+int64(len(line))+1 > logFileMax {
		logRotate()
	}
	if logOut != nil {
		w, _ := fmt.Fprintln(logOut, line)
		logSize += int64(w)
	}
}

// logRotate moves the full file aside and starts a new one. It is called
// with the lock held. If anything goes wrong the log carries on in the file
// it has, because losing the log is worse than a file that is too long.
func logRotate() {
	for i := logFileKeep - 1; i >= 1; i-- {
		os.Rename(fmt.Sprintf("%s.%d", logPath, i), fmt.Sprintf("%s.%d", logPath, i+1))
	}
	logOut.Close()
	if err := os.Rename(logPath, logPath+".1"); err != nil {
		logOut, _ = os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		logSize = 0 // try again after another ten megabytes
		return
	}
	logOut, _ = os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	logSize = 0
}

// logTail returns the newest lines held in memory, oldest first, at the
// given level or above. With n of zero or less it returns them all.
func logTail(n int, level string) []string {
	min := logLevels[level]
	logMu.Lock()
	defer logMu.Unlock()
	var out []string
	for i := 0; i < len(logRing); i++ {
		line := logRing[(logNext+i)%len(logRing)]
		if logLevels[lineLevel(line)] >= min {
			out = append(out, line)
		}
	}
	if n > 0 && len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}

// lineLevel reads the level back out of a log line.
func lineLevel(line string) string {
	_, rest, ok := strings.Cut(line, " level=")
	if !ok {
		return "info"
	}
	level, _, _ := strings.Cut(rest, " ")
	if _, ok := logLevels[level]; !ok {
		return "info"
	}
	return level
}

// logged remembers how a request was answered, for the line written about
// it afterwards.
type logged struct {
	http.ResponseWriter
	status int
	size   int64
	note   string
}

func (l *logged) WriteHeader(code int) {
	if l.status == 0 {
		l.status = code
	}
	l.ResponseWriter.WriteHeader(code)
}

func (l *logged) Write(b []byte) (int, error) {
	if l.status == 0 {
		l.status = http.StatusOK
	}
	n, err := l.ResponseWriter.Write(b)
	l.size += int64(n)
	return n, err
}

func (l *logged) Flush() {
	if f, ok := l.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack hands over the connection, which is how the gateway tunnels.
func (l *logged) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := l.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("this connection cannot be taken over")
	}
	if l.status == 0 {
		l.status = http.StatusOK
	}
	return h.Hijack()
}

// mark adds a word to the line that will be written about this request,
// such as where the answer came from or why it was refused.
func mark(w http.ResponseWriter, note string) {
	if l, ok := w.(*logged); ok {
		l.note = note
	}
}

// accessLog writes one line for every request. What went wrong is always
// written: a server fault as an error, a refusal as a warning. What went
// well is written at the level routine says for it.
func accessLog(next http.Handler, from func(*http.Request) string, routine func(*http.Request) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		l := &logged{ResponseWriter: w}
		next.ServeHTTP(l, r)
		if l.status == 0 {
			l.status = http.StatusOK
		}
		level := routine(r)
		switch {
		case l.status >= 500:
			level = "error"
		case l.status == 401 || l.status == 403 || l.status == 429:
			level = "warn"
		}
		// The path only: a query string can carry what a person typed.
		target := r.URL.Path
		if r.Method == http.MethodConnect || r.URL.Host != "" {
			target = r.Host + r.URL.Path
		}
		kv := []any{"method", r.Method, "path", target, "status", l.status, "bytes", l.size, "took", took(start), "from", from(r)}
		if l.note != "" {
			kv = append(kv, "note", l.note)
		}
		logf(level, "Request", kv...)
	})
}

// took says how long something lasted, for a log line.
func took(since time.Time) string {
	return time.Since(since).Round(time.Millisecond).String()
}
