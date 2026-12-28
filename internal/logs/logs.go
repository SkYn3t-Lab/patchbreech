// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package logs is the log of the portal, the agent and the gateway.
package logs

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
)

// Logging, the same for the portal, the agent and the gateway.
//
// Every line is "time=... level=... msg=..." followed by key=value pairs. It
// goes to standard output, which is where a service manager or a container
// engine collects it, and to a file of its own for each day, in a folder
// beside the program's other files. A day's file is deleted once it is older
// than the number of days logs are kept, ninety unless set otherwise. The
// portal keeps that number among its settings and hands it to its agents.
//
// The last few hundred lines are also held in memory at every level, debug
// included, whatever level is being written out. That is what the portal
// shows as "now" on its Logs page, and what an agent sends on with its
// reports so that its history can be read in the portal without visiting
// the machine.

var Levels = map[string]int{"debug": 0, "info": 1, "warn": 2, "error": 3, "fatal": 4}

type logLine struct {
	seq  uint64
	text string
}

var (
	logMu   sync.Mutex
	logMin  = 1
	Quiet   bool   // holds routine lines back, for commands whose output is a report and for the length of a scan or a job
	logDir  string // where the daily files are; empty when there are none
	logName = "patchbreech"
	logDays = DefaultLogDays
	logDay  string // the day the open file is for
	logOut  *os.File
	logRing []logLine
	logNext int
	logSeq  uint64
	logNow  = time.Now // replaced in tests
)

const (
	RingSize       = 400
	DefaultLogDays = 30
	MaxLogDays     = 3650
)

// Flags adds the logging settings to a command's flags. name is the
// program's part ("portal", "agent", "gateway") and begins each file's
// name. Call the function it returns once the flags have been parsed, with
// the folder to use when none was named.
func Flags(name string) func(defaultDir string) {
	level := flag.String("log-level", environ.Get("LOG_LEVEL", "info"), "how much to log: debug, info, warn or error")
	dir := flag.String("log-dir", environ.Get("LOG_DIR", ""), "folder for the daily log files; \"off\" writes none")
	days := flag.Int("log-days", environ.Int("LOG_DAYS", DefaultLogDays), "days to keep log files for")
	return func(defaultDir string) {
		d := *dir
		if d == "" {
			d = defaultDir
		}
		if d == "off" {
			d = ""
		}
		if err := Setup(name, *level, d, *days); err != nil {
			Logf("fatal", err.Error())
			os.Exit(1)
		}
	}
}

// Setup sets the level and opens today's file. A level that does not
// exist is an error. A folder that cannot be used is not: the program is
// worth more than its log file, so it says so and carries on without one.
func Setup(name, level, dir string, days int) error {
	if err := SetLevel(level); err != nil {
		return err
	}
	if days < 1 || days > MaxLogDays {
		return fmt.Errorf("log days must be between 1 and %d", MaxLogDays)
	}
	logMu.Lock()
	logName, logDays = name, days
	logMu.Unlock()
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		Logf("warn", "No log files will be written: the folder cannot be made", "folder", dir, "why", err.Error())
		return nil
	}
	probe, err := os.OpenFile(filepath.Join(dir, ".writable"), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		Logf("warn", "No log files will be written: the folder cannot be written to", "folder", dir, "why", err.Error())
		return nil
	}
	probe.Close()
	os.Remove(probe.Name())
	logMu.Lock()
	logDir = dir
	logMu.Unlock()
	logFaults(dir, name)
	return nil
}

// SetLevel changes how much is written out.
func SetLevel(level string) error {
	n, ok := Levels[strings.ToLower(level)]
	if !ok || n > 3 {
		return fmt.Errorf("log level %q is not one of debug, info, warn, error", level)
	}
	logMu.Lock()
	logMin = n
	logMu.Unlock()
	return nil
}

// SetDays changes how long log files are kept and deletes at once any
// that are now too old.
func SetDays(days int) {
	if days < 1 || days > MaxLogDays {
		return
	}
	logMu.Lock()
	defer logMu.Unlock()
	if days != logDays {
		logDays = days
		logPrune()
	}
}

// Anything that could be a credential is cut out of a line before it is
// kept or written anywhere.
var logSecrets = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(bearer\s+)[^\s"]+`),
	regexp.MustCompile(`(?i)(--enroll[ =])[^\s"]+`),
	regexp.MustCompile(`(?i)((?:password|passwd|secret|token|authorization|api[-_]?key)["']?\s*[=:]\s*["']?)[^\s"'&]+`),
	regexp.MustCompile(`(://[^/\s:@"]+:)[^@\s"]+(@)`),
}

func Redact(s string) string {
	for i, re := range logSecrets {
		if i == len(logSecrets)-1 {
			s = re.ReplaceAllString(s, "${1}[hidden]${2}")
			continue
		}
		s = re.ReplaceAllString(s, "${1}[hidden]")
	}
	return s
}

// Logf writes one line. After the message come pairs of a key and a value:
//
//	logf("warn", "Sign-in refused", "name", name, "from", addr)
func Logf(level, msg string, kv ...any) {
	logWrite(level, logFormat(level, msg, kv...))
}

// While the log is quiet, which it is for the length of a scan and of a
// job, a line that is not an error is not written and not lost: it is
// kept, with the time it was made, and written when the quiet is lifted
// (Unquiet), in the order the lines were made. An agent that only
// dropped them never printed why a scan could not say what an update
// fixes, or what a job did to each container. A command that stays quiet
// to its end, because what it prints on standard output is a report, never
// writes them. An error is written at once, quiet or not.
//
// logHeld is what was kept, oldest first; logHeldLost is how many older
// ones were dropped to keep to logHeldMost. The bound is for one quiet
// stretch and is there so that a job that never ends cannot fill the
// memory. It is set by the most a real stretch makes: a job that replaces
// a container makes up to six lines for it, and a first scan up to three
// for each container, so 2000 is some 330 containers replaced in one job.
var (
	logHeld     []string
	logHeldLost int
)

const logHeldMost = 2000

// Unquiet ends a quiet and writes what was kept during it. An agent
// calls it after each scan and each job, so that nothing kept waits for a
// later line that a stopping agent might never write.
func Unquiet() {
	logMu.Lock()
	defer logMu.Unlock()
	Quiet = false
	logFlushHeld()
}

// logFlushHeld writes the kept lines, with the lock held and the log not
// quiet. When some were dropped, a line says how many, first.
func logFlushHeld() {
	if len(logHeld) == 0 {
		return
	}
	held, lost := logHeld, logHeldLost
	logHeld, logHeldLost = nil, 0
	if lost > 0 {
		line := logFormat("warn", "Lines made while the log was quiet were dropped, the oldest first, because more were made than are kept", "dropped", lost, "kept", len(held))
		logRecord(line)
		logEmit(line)
	}
	for _, line := range held {
		logEmit(line)
	}
}

// asJSON says each line is one JSON object. It is set only by the container
// updater: the portal, the agent and the gateway read their own lines back.
var asJSON bool

// SetFormat chooses the form of a line: "text" (also "logfmt" and "auto",
// as Watchtower names it) or "json".
func SetFormat(format string) error {
	switch strings.ToLower(format) {
	case "", "text", "logfmt", "auto":
		asJSON = false
	case "json":
		asJSON = true
	default:
		return fmt.Errorf("log format %q is not one of text and json", format)
	}
	return nil
}

func jsonLine(level, msg string, kv ...any) string {
	var b strings.Builder
	quoted := func(v any) []byte {
		q, _ := json.Marshal(v)
		return q
	}
	fmt.Fprintf(&b, `{"time":%s,"level":%s,"msg":%s`, quoted(logNow().Format(time.RFC3339)), quoted(level), quoted(Redact(msg)))
	for i := 0; i+1 < len(kv); i += 2 {
		fmt.Fprintf(&b, ",%s:%s", quoted(fmt.Sprint(kv[i])), quoted(Redact(strings.TrimSpace(fmt.Sprint(kv[i+1])))))
	}
	b.WriteByte('}')
	return b.String()
}

func logFormat(level, msg string, kv ...any) string {
	if asJSON {
		return jsonLine(level, msg, kv...)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "time=%q level=%s msg=%q", logNow().Format(time.RFC3339), level, Redact(msg))
	for i := 0; i+1 < len(kv); i += 2 {
		v := Redact(strings.TrimSpace(fmt.Sprint(kv[i+1])))
		if v == "" || strings.ContainsFunc(v, endsValue) {
			fmt.Fprintf(&b, " %v=%q", kv[i], v)
		} else {
			fmt.Fprintf(&b, " %v=%s", kv[i], v)
		}
	}
	return b.String()
}

// endsValue says whether a character has to be written inside quotes: one
// that would end a value where the line is read (a space, a quote, an equals
// sign), and every one that is not printable. A carriage return in a
// request's path would otherwise draw over the line on a terminal.
func endsValue(r rune) bool {
	return r == ' ' || r == '"' || r == '=' || !unicode.IsPrint(r)
}

// OneLine makes what another machine sent one line where it is read: a tab
// stays, and every other character that is not printable becomes a space.
func OneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, s)
}

// logWrite puts one made line in the record and then writes it, keeps it
// for the end of a quiet, or drops it as below the level asked for. Lines
// kept during a quiet that is over go first.
func logWrite(level, line string) {
	logMu.Lock()
	defer logMu.Unlock()
	logRecord(line)
	n := Levels[level]
	if n < logMin {
		return
	}
	// With everything asked for, a quiet holds nothing back.
	if Quiet && logMin > 0 && n < 3 {
		if len(logHeld) >= logHeldMost {
			logHeld = logHeld[1:]
			logHeldLost++
		}
		logHeld = append(logHeld, line)
		return
	}
	if !Quiet {
		logFlushHeld()
	}
	logEmit(line)
}

// logRecord keeps a line in memory, where the newest are read back from.
// The lock is held.
func logRecord(line string) {
	logSeq++
	if len(logRing) < RingSize {
		logRing = append(logRing, logLine{logSeq, line})
	} else {
		logRing[logNext] = logLine{logSeq, line}
		logNext = (logNext + 1) % RingSize
	}
}

// logOnError is set by a command whose standard output is a report, and
// moves every line the log writes to standard error.
var logOnError bool

// ToStandardError is called once, first thing, by a command that prints
// a report on standard output. An agent, a portal and a gateway never call
// it: their service managers and containers read the log from standard
// output.
func ToStandardError() {
	logMu.Lock()
	logOnError = true
	logMu.Unlock()
}

// logStream is where the log writes, apart from its files. The lock is
// held.
func logStream() *os.File {
	if logOnError {
		return os.Stderr
	}
	return os.Stdout
}

// logEmit writes a line to the log's stream and to the day's file. The
// lock is held.
func logEmit(line string) {
	fmt.Fprintln(logStream(), line)
	if sending != nil {
		sending.take(line)
	}
	if f := logToday(); f != nil {
		_, err := fmt.Fprintln(f, line)
		logKept(err)
	}
}

// logFileLost says the last thing written to a log file was not taken.
var logFileLost bool

// logKept is told what writing to a log file answered, with the lock
// held. Every line is written to standard output whatever becomes of the
// file, so a file that cannot be written to, on a full disk for one,
// costs the Logs page its lines and nothing else: but nobody would know.
// It says so there once, when it begins, and once when it is over.
func logKept(err error) {
	switch {
	case err != nil && !logFileLost:
		logFileLost = true
		fmt.Fprintf(logStream(), "time=%q level=error msg=%q why=%q\n", logNow().Format(time.RFC3339), "Log lines cannot be written to their files. Until they can, they are written here only, and the Logs page will not have them", err.Error())
	case err == nil && logFileLost:
		logFileLost = false
		fmt.Fprintf(logStream(), "time=%q level=info msg=%q\n", logNow().Format(time.RFC3339), "Log lines are written to their files again")
	}
}

var logFileDay = regexp.MustCompile(`-(\d{4}-\d{2}-\d{2})\.log$`)

// logToday returns the open file for today, starting a new one when the
// day has changed, which is also when files that are too old are deleted.
// It is called with the lock held and returns nil when no files are kept.
func logToday() *os.File {
	if logDir == "" {
		return nil
	}
	day := logNow().Format("2006-01-02")
	if day == logDay && logOut != nil {
		return logOut
	}
	if logOut != nil {
		logOut.Close()
	}
	f, err := os.OpenFile(filepath.Join(logDir, logName+"-"+day+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		// Tried again at the next line.
		logOut = nil
		logKept(err)
		return nil
	}
	logOut = f
	logDay = day
	logPrune()
	return logOut
}

// logPrune deletes every day's file older than the number of days kept,
// whichever part of the program wrote it. It is called with the lock held.
func logPrune() {
	if logDir == "" {
		return
	}
	oldest := logNow().AddDate(0, 0, -logDays).Format("2006-01-02")
	entries, _ := os.ReadDir(logDir)
	for _, e := range entries {
		if m := logFileDay.FindStringSubmatch(e.Name()); m != nil && m[1] < oldest {
			os.Remove(filepath.Join(logDir, e.Name()))
		}
	}
}

// Append adds lines to another daily file in the same folder. The portal
// keeps each device's log this way, under a name of its own.
func Append(name string, lines []string) {
	logMu.Lock()
	defer logMu.Unlock()
	if logDir == "" || len(lines) == 0 {
		return
	}
	f, err := os.OpenFile(filepath.Join(logDir, name+"-"+logNow().Format("2006-01-02")+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		logKept(err)
		return
	}
	defer f.Close()
	for _, l := range lines {
		if _, err = fmt.Fprintln(f, l); err != nil {
			break
		}
	}
	logKept(err)
}

// DaysOf lists the days there is a file for under a name, newest first.
func DaysOf(name string) []string {
	logMu.Lock()
	dir := logDir
	logMu.Unlock()
	if dir == "" {
		return nil
	}
	var days []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if m := logFileDay.FindStringSubmatch(e.Name()); m != nil && e.Name() == name+"-"+m[1]+".log" {
			days = append(days, m[1])
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(days)))
	return days
}

// Read returns the lines of one day's file under a name, oldest first,
// at the given level or above: at most the last max of them, read from at
// most the last few megabytes of the file.
func Read(name, day, level string, max int) []string {
	path := Path(name, day)
	if path == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	const most = 4 << 20
	cut := false
	if st, err := f.Stat(); err == nil && st.Size() > most {
		f.Seek(-most, io.SeekEnd)
		cut = true
	}
	b, _ := io.ReadAll(f)
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if cut && len(lines) > 0 {
		lines = lines[1:] // the first is probably half a line
	}
	min := Levels[level]
	out := lines[:0]
	for _, l := range lines {
		if l != "" && Levels[lineLevel(l)] >= min {
			out = append(out, l)
		}
	}
	if max > 0 && len(out) > max {
		out = out[len(out)-max:]
	}
	return out
}

// Path is the file for one day under a name. It is empty when no files
// are kept or the day is not a date.
// Find reads a whole day's log for the lines at a level or above that
// hold a piece of text, without regard to case. It returns the newest max
// of them, oldest first, and how many there were. The file is read line by
// line, so its size costs time and not memory.
func Find(name, day, level, text string, max int) ([]string, int) {
	path := Path(name, day)
	if path == "" {
		return nil, 0
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0
	}
	defer f.Close()
	text = strings.ToLower(text)
	least := Levels[level]
	var kept []string
	found := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		l := sc.Text()
		if l == "" || Levels[lineLevel(l)] < least || !strings.Contains(strings.ToLower(l), text) {
			continue
		}
		found++
		kept = append(kept, l)
		if len(kept) > 2*max {
			kept = append(kept[:0], kept[len(kept)-max:]...)
		}
	}
	if len(kept) > max {
		kept = kept[len(kept)-max:]
	}
	return kept, found
}

func Path(name, day string) string {
	logMu.Lock()
	defer logMu.Unlock()
	if logDir == "" || !logFileDay.MatchString("-"+day+".log") {
		return ""
	}
	return filepath.Join(logDir, name+"-"+day+".log")
}

// Tail returns the newest lines held in memory, oldest first, at the
// given level or above. With n of zero or less it returns them all.
func Tail(n int, level string) []string {
	min := Levels[level]
	logMu.Lock()
	defer logMu.Unlock()
	var out []string
	for i := 0; i < len(logRing); i++ {
		line := logRing[(logNext+i)%len(logRing)].text
		if Levels[lineLevel(line)] >= min {
			out = append(out, line)
		}
	}
	if n > 0 && len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}

// Since returns the lines held in memory that were written after the
// one numbered seq, oldest first, and the number of the newest. An agent
// uses it to send the portal each line once.
func Since(seq uint64) ([]string, uint64) {
	logMu.Lock()
	defer logMu.Unlock()
	var out []string
	for i := 0; i < len(logRing); i++ {
		if l := logRing[(logNext+i)%len(logRing)]; l.seq > seq {
			out = append(out, l.text)
		}
	}
	return out, logSeq
}

// lineLevel reads the level back out of a log line.
func lineLevel(line string) string {
	_, rest, ok := strings.Cut(line, " level=")
	if strings.HasPrefix(line, "{") {
		_, rest, ok = strings.Cut(line, `,"level":"`)
		rest = strings.Replace(rest, `"`, " ", 1)
	}
	if !ok {
		return "info"
	}
	level, _, _ := strings.Cut(rest, " ")
	if _, ok := Levels[level]; !ok {
		return "info"
	}
	return level
}

// Reset puts the logger back as a program starts with it, for tests.
func Reset() {
	logMu.Lock()
	defer logMu.Unlock()
	if logOut != nil {
		logOut.Close()
	}
	// The runtime lets go of the file for its last words as well: Windows
	// deletes no file that is open.
	debug.SetCrashOutput(nil, debug.CrashOptions{})
	logOut, logDir, logDay, logMin, logDays, logNow, logName = nil, "", "", 1, DefaultLogDays, time.Now, "patchbreech"
	logFileLost, sending = false, nil
	Quiet, logOnError, logHeld, logHeldLost = false, false, nil, 0
	asJSON = false
}

// HeldNow is how many lines wait for the quiet to end.
func HeldNow() int { return len(logHeld) }
