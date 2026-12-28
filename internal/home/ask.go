// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/services"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// The commands below ask the running service what the page asks it, and
// end: they are the page for a script or an AI assistant. Each takes
// --json, and then prints what the service answered and nothing else.

// asks are those commands.
var asks = []string{"status", "updates", "check", "install", "skip", "stop", "restart", "programs", "policy", "source", "uninstall", "leftovers", "reinstall", "rollback", "history", "schedule", "notifications", "setup"}

// explained says of each command what is written after it and what it does. A
// test holds it to asks, and the manual has the same.
var explained = map[string][2]string{
	"open":          {"[--small]", "Opens the window; --small the small one beside the clock."},
	"status":        {"", "How the computer is: the updates that wait, the last check, a restart that is needed, the next run."},
	"updates":       {"", "Each update that waits: its key, its name, from which version to which."},
	"check":         {"", "Looks for updates now and waits for the answer."},
	"install":       {"--all | --security | KEY...", "Installs updates and waits. --at TIME plans them for later; --at off takes that back."},
	"skip":          {"KEY", "Passes one version of an update over; --back has it offered again."},
	"stop":          {"", "Ends a running installation after the update it is on, or cancels an uninstall."},
	"restart":       {"", "Restarts the computer in a minute."},
	"programs":      {"", "Every program: its key, its name, its version and how it is updated."},
	"policy":        {"KEY automatic|manual|excluded", "How one program is updated from now on."},
	"source":        {"KEY [ADDRESS]", "The update source of a program that no source of packages knows. With an address the page is looked at; --keep keeps it, --drop forgets it."},
	"uninstall":     {"KEY", "Uninstalls a program and waits."},
	"leftovers":     {"[--delete KEY [FOLDER...] | --keep KEY]", "What uninstalled programs left behind: listed, deleted or left."},
	"reinstall":     {"KEY", "Installs a program again that was uninstalled from here."},
	"rollback":      {"KEY", "Goes back to the version before a program's last update."},
	"history":       {"", "What was installed and uninstalled, newest first."},
	"schedule":      {"[--mode plan|now|safe|off] [--days mon,thu] [--from 03:00] ...", "The schedule. An option changes one thing of it; --set FILE keeps a whole one."},
	"notifications": {"[action|all|off]", "When a notification is shown."},
	"setup":         {"", "Answers the first screen: from then on updates are installed as the schedule says."},
	"mcp":           {"", "Serves these commands as tools to an AI assistant, over the Model Context Protocol on standard input and output."},
}

// everyWord is each word that may follow "patchbreech home".
func everyWord() []string { return append(append([]string{"open"}, asks...), "mcp") }

// Helps says whether help was asked for in place of a command.
func Helps(args []string) bool {
	return len(args) > 1 && slices.Contains([]string{"help", "--help", "-help", "-h"}, args[1])
}

// HelpWords is what "patchbreech home help" prints.
func HelpWords() string {
	var b strings.Builder
	b.WriteString("patchbreech home COMMAND: the updates of this computer, from a terminal or a script.\n\n")
	for _, name := range everyWord() {
		fmt.Fprintf(&b, "  %s\n      %s\n", strings.TrimSpace(name+" "+explained[name][0]), explained[name][1])
	}
	b.WriteString(`
A KEY is the first thing on a line of "updates" or "programs". It holds a |,
so write it in quotes: patchbreech home skip "winget|7zip.7zip"
Each command but open takes --json, which prints the service's answer as JSON,
and --help, which lists its options.
A command ends with 0 when it did what was asked, 1 when the service did not
answer or refused, 2 when it was mistyped, 3 when something did not end as asked.
With no command, "patchbreech home" is the service itself.
`)
	return b.String()
}

// Asks says whether the command is one of them.
func Asks(args []string) bool { return len(args) > 1 && slices.Contains(asks, args[1]) }

// The exit codes of those commands.
const (
	exitRefused = 1 // the service could not be asked, or refused
	exitWrong   = 2 // the command was not typed as it has to be
	exitNotAll  = 3 // something asked for did not end as installed
)

// asker is one that the service let in, as it lets a browser in.
type asker struct {
	base, cookie string
	client       *http.Client
}

// enter gets let in with the key of the computer.
func enter(folder string, port int) (*asker, error) {
	key, err := readKey(folder)
	if err != nil {
		return nil, errors.New("This account may not use these commands: only the account that installed patchbreech may read its key.")
	}
	a := &asker{base: "http://127.0.0.1:" + strconv.Itoa(port), client: &http.Client{
		Timeout: 30 * time.Second,
		// Never through a proxy, and never led elsewhere: the key stays on
		// this computer.
		Transport:     &http.Transport{Proxy: nil},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	return a, a.letIn(hex.EncodeToString(key))
}

func (a *asker) letIn(key string) error {
	var got struct{ Code string }
	if err := a.ask("POST", "/api/code", nil, &got, "Authorization", "Bearer "+key); err != nil {
		return err
	}
	r, err := http.NewRequest("GET", a.base+"/in?code="+got.Code, nil)
	if err != nil {
		return err
	}
	res, err := a.client.Do(r)
	if err != nil {
		return errors.New("patchbreech does not answer on this computer: " + err.Error())
	}
	res.Body.Close()
	for _, c := range res.Cookies() {
		if c.Name == cookie {
			a.cookie = c.Name + "=" + c.Value
		}
	}
	if a.cookie == "" {
		return errors.New("patchbreech did not let this command in.")
	}
	return nil
}

// ask makes one request and reads its answer into out.
func (a *asker) ask(method, path string, send, out any, with ...string) error {
	var body io.Reader
	if send != nil {
		b, err := json.Marshal(send)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	r, err := http.NewRequest(method, a.base+path, body)
	if err != nil {
		return err
	}
	if method != "GET" {
		// A change is taken from the page's own address alone.
		r.Header.Set("Origin", a.base)
		r.Header.Set("Content-Type", "application/json")
	}
	if a.cookie != "" {
		r.Header.Set("Cookie", a.cookie)
	}
	for i := 0; i+1 < len(with); i += 2 {
		r.Header.Set(with[i], with[i+1])
	}
	res, err := a.client.Do(r)
	if err != nil {
		return errors.New("patchbreech does not answer on this computer: " + err.Error())
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return errors.New("patchbreech's answer broke off: " + err.Error())
	}
	if res.StatusCode != http.StatusOK {
		var said struct{ Error string }
		json.Unmarshal(b, &said)
		if said.Error == "" {
			said.Error = http.StatusText(res.StatusCode)
		}
		return errors.New(said.Error)
	}
	if out == nil {
		return nil
	}
	if raw, ok := out.(*json.RawMessage); ok {
		*raw = b
		return nil
	}
	return json.Unmarshal(b, out)
}

// state asks how the computer is, and keeps the answer's own words too.
func (a *asker) state() (State, json.RawMessage, error) {
	var raw json.RawMessage
	var s State
	if err := a.ask("GET", "/api/state", nil, &raw); err != nil {
		return s, nil, err
	}
	return s, raw, json.Unmarshal(raw, &s)
}

// until asks every other second until done says so, or ctx ends.
func (a *asker) until(ctx context.Context, wait time.Duration, done func(State) bool) (State, json.RawMessage, error) {
	for {
		s, raw, err := a.state()
		if err != nil || done(s) {
			return s, raw, err
		}
		select {
		case <-ctx.Done():
			return s, raw, errors.New("Stopped waiting. What was asked for goes on: \"patchbreech home status\" says how it stands.")
		case <-time.After(wait):
		}
	}
}

// chosen is the keys of the updates a command names: all, the security
// updates, or each by its key as "patchbreech home updates" prints it.
func chosen(s State, all, security bool, named []string) ([]string, error) {
	var keys []string
	switch {
	case all && !security && len(named) == 0:
		for _, u := range s.Updates {
			keys = append(keys, u.Key)
		}
	case security && !all && len(named) == 0:
		for _, u := range s.Updates {
			if u.Security {
				keys = append(keys, u.Key)
			}
		}
	case !all && !security && len(named) > 0:
		for _, k := range named {
			if !slices.ContainsFunc(s.Updates, func(u Waiting) bool { return u.Key == k }) {
				return nil, fmt.Errorf("There is no update with the key %q: \"patchbreech home updates\" lists them.", k)
			}
			keys = append(keys, k)
		}
	default:
		return nil, errors.New("Say which updates: --all, --security, or the keys that \"patchbreech home updates\" prints.")
	}
	if len(keys) == 0 {
		return nil, errNothing
	}
	return keys, nil
}

var errNothing = errors.New("There is nothing of that kind to install.")

// first is the newest entry of a history, or none.
func first(es []Entry) Entry {
	if len(es) == 0 {
		return Entry{}
	}
	return es[0]
}

func when(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	return t.Local().Format("2006-01-02 15:04")
}

// typedTime reads a time a person typed: with its zone as RFC 3339 has it, or
// a day and a time in this computer's own time.
func typedTime(typed string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, typed); err == nil {
		return t, nil
	}
	for _, form := range []string{"2006-01-02T15:04", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(form, typed, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, errors.New("Write the time as 2026-12-31T03:00, in this computer's time.")
}

// dayNames are the days as a command takes them. Sunday is 0, as a schedule
// keeps them.
var dayNames = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

func dayOf(word string) (int, error) {
	if i := slices.Index(dayNames, strings.ToLower(strings.TrimSpace(word))); i >= 0 {
		return i, nil
	}
	return 0, fmt.Errorf("%q is no day: write mon, tue, wed, thu, fri, sat or sun.", word)
}

// planOptions are the options of "patchbreech home schedule" that change one
// thing of the schedule each, with the words each takes; none means any.
var planOptions = map[string][]string{
	"mode": {"plan", "now", "safe", "off"}, "every": {"day", "week", "two", "month"}, "security": {"now", "day", "plan"},
	"wake": {"yes", "no"}, "late": {"yes", "no"}, "nth": {"1", "2", "3", "4", "5"},
	"days": nil, "day": nil, "from": nil, "until": nil, "hold": nil,
}

// planWith is a schedule with what a command named changed and the rest as
// it was, which is how the page changes one too.
func planWith(p Schedule, typed map[string]string) (Schedule, error) {
	for name, v := range typed {
		if words := planOptions[name]; words != nil && !slices.Contains(words, v) {
			return p, fmt.Errorf("--%s takes %s.", name, strings.Join(words[:len(words)-1], ", ")+" or "+words[len(words)-1])
		}
		var err error
		switch name {
		case "mode":
			p.Mode = v
		case "every":
			p.Every = v
		case "security":
			p.Security = v
		case "from":
			p.From = v
		case "until":
			p.Until = v
		case "wake":
			p.Wake = v == "yes"
		case "late":
			p.Late = v == "yes"
		case "nth":
			p.Nth, err = strconv.Atoi(v)
		case "day":
			p.Day, err = dayOf(v)
		case "days":
			p.Days = []int{}
			for _, word := range strings.Split(v, ",") {
				d, e := dayOf(word)
				if e != nil {
					return p, e
				}
				if !slices.Contains(p.Days, d) {
					p.Days = append(p.Days, d)
				}
			}
			slices.Sort(p.Days)
		case "hold":
			p.Hold = []string{}
			for _, word := range strings.Split(v, ",") {
				if word = strings.TrimSpace(word); word != "none" && !slices.Contains(p.Hold, word) {
					p.Hold = append(p.Hold, word)
				}
			}
		}
		if err != nil {
			return p, err
		}
	}
	return p, nil
}

// size says how much room something takes, as a person reads it.
func size(bytes int64) string {
	switch {
	case bytes >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(bytes)/(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1<<20))
	}
	return fmt.Sprintf("%d KB", (bytes+1023)/1024)
}

// versions says from which version to which, with what is known of them.
func versions(from, to string) string {
	if from == "" || to == "" {
		return from + to
	}
	return from + " -> " + to
}

// statusWords says how the computer is, in a few lines.
func statusWords(s State) string {
	security := 0
	for _, u := range s.Updates {
		if u.Security {
			security++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "patchbreech %s on %s\n", s.Version, s.Host)
	fmt.Fprintf(&b, "updates: %d, of them security updates: %d\n", len(s.Updates), security)
	fmt.Fprintf(&b, "checked: %s\n", when(s.Looked))
	fmt.Fprintf(&b, "restart needed: %s\n", map[bool]string{true: "yes", false: "no"}[s.Restart])
	if s.Next.IsZero() {
		b.WriteString("next run: none planned\n")
	} else {
		fmt.Fprintf(&b, "next run: %s\n", when(s.Next))
	}
	if s.Support != nil {
		fmt.Fprintf(&b, "system support: %s\n", s.Support.Text)
	}
	if s.Once != nil {
		fmt.Fprintf(&b, "planned once: %s, updates: %d\n", when(s.Once.At), len(s.Once.Keys))
	}
	switch {
	case s.Looking:
		b.WriteString("now: checking for updates\n")
	case s.Work != nil && !s.Work.Done:
		b.WriteString("now: installing\n")
	case s.Removing != "":
		fmt.Fprintf(&b, "now: uninstalling or installing %s\n", s.Removing)
	}
	if !s.SetUp {
		b.WriteString("not set up yet: nothing installs by itself before the first screen of the page is answered\n")
	}
	for name, why := range s.Errors {
		fmt.Fprintf(&b, "problem with %s: %s\n", name, why)
	}
	return b.String()
}

func updateWords(us []Waiting) string {
	var b strings.Builder
	for _, u := range us {
		kind := ""
		if u.Security {
			kind = "\tsecurity"
		}
		if u.Likelihood > 0 {
			kind += "\tEPSS " + updates.Likelihood{Score: u.Likelihood}.Percent()
		}
		if u.Skipped {
			kind += "\tskipped"
		}
		fmt.Fprintf(&b, "%s\t%s\t%s%s\n", u.Key, u.Title, versions(u.From, u.To), kind)
	}
	return b.String()
}

// workWords says how each update of an installation ended, and whether
// every one was installed.
func workWords(w *Work) (string, bool) {
	if w == nil {
		return "", true
	}
	var b strings.Builder
	all := true
	for _, k := range w.Keys {
		title := k
		if i := slices.IndexFunc(w.Of, func(u Waiting) bool { return u.Key == k }); i >= 0 {
			title = w.Of[i].Title
		}
		fmt.Fprintf(&b, "%s\t%s\t%s", w.State[k], k, title)
		if w.Why[k] != "" {
			fmt.Fprintf(&b, "\t%s", w.Why[k])
		}
		b.WriteByte('\n')
		all = all && w.State[k] == "installed"
	}
	return b.String(), all
}

// AskCommand is "patchbreech home status" and the commands beside it.
func AskCommand(what string) {
	os.Exit(askCommand(what, os.Args[1:], services.HomeFolder(), os.Stdin, os.Stdout, os.Stderr, 2*time.Second))
}

// optionsSaid are what a command's options say once they were read.
type optionsSaid struct {
	folder                                                  *string
	port                                                    *int
	asJSON, all, security, noWait, keep, drop, remove, back *bool
	set, at                                                 *string
}

// optionsFor are the options a command takes.
func optionsFor(what, defaultFolder string) (*flag.FlagSet, optionsSaid) {
	options := flag.NewFlagSet("patchbreech home "+what, flag.ContinueOnError)
	folder := options.String("state", defaultFolder, "folder the service keeps its things in")
	port := options.Int("port", Port, "port of the page")
	asJSON := options.Bool("json", false, "print what the service answers, as JSON, and nothing else")
	all, security, noWait, set, at := new(bool), new(bool), new(bool), new(string), new(string)
	keep, drop, remove, back := new(bool), new(bool), new(bool), new(bool)
	switch what {
	case "skip":
		back = options.Bool("back", false, "have a version that was skipped offered again")
	case "source":
		keep = options.Bool("keep", false, "keep the page as the program's update source from now on")
		drop = options.Bool("drop", false, "forget the program's update source")
	case "leftovers":
		remove = options.Bool("delete", false, "delete what the program left behind: every folder, or the ones named after its key")
		keep = options.Bool("keep", false, "leave what the program left behind, and list it no more")
	case "install":
		all = options.Bool("all", false, "every update there is")
		security = options.Bool("security", false, "the security updates alone")
		noWait = options.Bool("no-wait", false, "do not wait for the installation to end")
		at = options.String("at", "", "install them at this time and not now, as 2026-12-31T03:00 in this computer's time; off takes a planned time back")
	case "check", "uninstall", "reinstall", "rollback":
		noWait = options.Bool("no-wait", false, "do not wait for it to end")
	case "schedule":
		set = options.String("set", "", "a file with the schedule to keep from now on, as this command prints it with --json; - is standard input")
		options.String("mode", "", "plan (at the times of the schedule), now (as soon as an update is found), safe (security updates alone) or off")
		options.String("every", "", "how often: day, week, two (every second week) or month")
		options.String("days", "", "the days of a weekly run, as mon,thu")
		options.String("nth", "", "which one of the month a monthly run is on: 1 to 5, and 5 is the last")
		options.String("day", "", "the day of a monthly run, as wed")
		options.String("from", "", "when a run starts, as 03:00")
		options.String("until", "", "the latest start, as 06:00: no run begins after it")
		options.String("security", "", "when security updates are installed: now, day (each day at the start time) or plan (with the others)")
		options.String("wake", "", "yes or no: wake the computer for a run")
		options.String("late", "", "yes or no: make up for a missed run after the next start")
		options.String("hold", "", "what a run waits for the end of: screen, microphone, battery, metered, several with commas, or none")
	}
	return options, optionsSaid{folder, port, asJSON, all, security, noWait, keep, drop, remove, back, set, at}
}

func askCommand(what string, args []string, defaultFolder string, in io.Reader, out, errs io.Writer, wait time.Duration) int {
	options, as := optionsFor(what, defaultFolder)
	options.SetOutput(errs)
	folder, port, asJSON, all, security, noWait := as.folder, as.port, as.asJSON, as.all, as.security, as.noWait
	keep, drop, remove, back, set, at := as.keep, as.drop, as.remove, as.back, as.set, as.at
	// What the command is for and takes, with its options as people type them.
	options.Usage = func() {
		fmt.Fprintf(options.Output(), "%s\n    %s\n\nOptions:\n", strings.TrimSpace("patchbreech home "+what+" "+explained[what][0]), explained[what][1])
		options.VisitAll(func(f *flag.Flag) {
			fmt.Fprintf(options.Output(), "  --%s\n      %s\n", f.Name, f.Usage)
		})
	}
	if slices.ContainsFunc(args, func(a string) bool { return a == "--help" || a == "-help" || a == "-h" }) {
		options.SetOutput(out)
		options.Usage()
		return 0
	}
	// An option may stand before or after a name, as people type them.
	var names []string
	for rest := args; ; {
		if err := options.Parse(rest); err != nil {
			return exitWrong
		}
		if options.NArg() == 0 {
			break
		}
		names, rest = append(names, options.Arg(0)), options.Args()[1:]
	}
	typed := map[string]string{}
	options.Visit(func(f *flag.Flag) {
		if _, ok := planOptions[f.Name]; ok && what == "schedule" {
			typed[f.Name] = f.Value.String()
		}
	})
	fail := func(code int, err error) int {
		if *asJSON {
			json.NewEncoder(out).Encode(map[string]string{"error": err.Error()})
		} else {
			fmt.Fprintln(errs, err.Error())
		}
		return code
	}
	wrong := ""
	switch what {
	case "install":
	case "uninstall", "reinstall", "rollback":
		if len(names) != 1 {
			wrong = "Name one program, by the key that \"patchbreech home programs\" prints."
		}
	case "skip":
		if len(names) != 1 {
			wrong = "Name one update, by the key that \"patchbreech home updates\" prints."
		}
	case "policy":
		if len(names) != 2 || !slices.Contains([]string{Automatic, Manual, Excluded}, names[1]) {
			wrong = "Name a program by the key that \"patchbreech home programs\" prints, and how it is updated from now on: automatic, manual or excluded."
		}
	case "source":
		if *keep && *drop || *drop && len(names) != 1 || *keep && len(names) != 2 || len(names) < 1 || len(names) > 2 {
			wrong = "Name a program by its key. With the address of its publisher's download page after it, the page is looked at, and --keep keeps it as the program's update source; --drop with the key alone forgets the source."
		}
	case "notifications":
		if len(names) > 1 || len(names) == 1 && !slices.Contains(tells, names[0]) {
			wrong = "Say action (only what needs you), all (every installation as well) or off. With nothing it says how it is set."
		}
	case "leftovers":
		if *keep && *remove || *keep && len(names) != 1 || *remove && len(names) < 1 || !*keep && !*remove && len(names) > 0 {
			wrong = "With nothing it lists what uninstalled programs left behind. --delete with a program's key deletes its folders, or only the folders named after the key; --keep with a key leaves them and lists them no more."
		}
	default:
		if len(names) > 0 {
			wrong = "This command takes no names."
		}
	}
	if wrong != "" {
		return fail(exitWrong, errors.New(wrong))
	}
	agreed := json.RawMessage(`{"ok":true}`)
	a, err := enter(*folder, *port)
	if err != nil {
		return fail(exitRefused, err)
	}
	ctx, stop := hostos.UntilStopped()
	defer stop()
	show := func(raw json.RawMessage, words string) {
		if *asJSON {
			var tidy bytes.Buffer
			if json.Compact(&tidy, raw) == nil {
				tidy.WriteByte('\n')
				out.Write(tidy.Bytes())
			}
			return
		}
		io.WriteString(out, words)
	}
	part := func(raw json.RawMessage, name string) json.RawMessage {
		var m map[string]json.RawMessage
		json.Unmarshal(raw, &m)
		return m[name]
	}

	switch what {
	case "status", "updates", "schedule":
		if what == "schedule" && (*set != "" || len(typed) > 0) {
			// The schedule of a file, or the one there is, with what the
			// options name changed.
			var plan Schedule
			if *set != "" {
				var b []byte
				if *set == "-" {
					b, err = io.ReadAll(io.LimitReader(in, 1<<20))
				} else {
					b, err = os.ReadFile(*set)
				}
				if err == nil {
					d := json.NewDecoder(bytes.NewReader(text.OfFile(b)))
					d.DisallowUnknownFields()
					err = d.Decode(&plan)
				}
				if err != nil {
					return fail(exitWrong, errors.New("The schedule could not be read: "+err.Error()))
				}
			} else {
				now, _, err := a.state()
				if err != nil {
					return fail(exitRefused, err)
				}
				plan = now.Schedule
			}
			if plan, err = planWith(plan, typed); err != nil {
				return fail(exitWrong, err)
			}
			if err := a.ask("POST", "/api/schedule", asked{Schedule: &plan}, nil); err != nil {
				return fail(exitRefused, err)
			}
		}
		s, raw, err := a.state()
		if err != nil {
			return fail(exitRefused, err)
		}
		switch what {
		case "status":
			show(raw, statusWords(s))
		case "updates":
			show(part(raw, "updates"), updateWords(s.Updates))
		default:
			pretty, _ := json.MarshalIndent(s.Schedule, "", "  ")
			show(part(raw, "schedule"), string(pretty)+"\nnext run: "+when(s.Next)+"\n")
		}
	case "programs":
		var raw json.RawMessage
		if err := a.ask("GET", "/api/programs", nil, &raw); err != nil {
			return fail(exitRefused, err)
		}
		var ps []Program
		json.Unmarshal(raw, &ps)
		var b strings.Builder
		for _, p := range ps {
			fmt.Fprintf(&b, "%s\t%s\t%s", p.Key, p.Name, p.Version)
			if p.Way != "" {
				fmt.Fprintf(&b, "\t%s", p.Way)
			}
			b.WriteByte('\n')
		}
		show(raw, b.String())
	case "history":
		// All of it: the service gives a page at a time, as its own page
		// asks for it.
		whole := struct {
			Entries []Entry `json:"entries"`
			All     int     `json:"all"`
		}{Entries: []Entry{}}
		for {
			var got struct {
				Entries []Entry
				All     int
			}
			if err := a.ask("GET", "/api/history?from="+strconv.Itoa(len(whole.Entries)), nil, &got); err != nil {
				return fail(exitRefused, err)
			}
			whole.Entries, whole.All = append(whole.Entries, got.Entries...), got.All
			if len(got.Entries) == 0 || len(whole.Entries) >= got.All {
				break
			}
		}
		raw, _ := json.Marshal(whole)
		var b strings.Builder
		for _, e := range whole.Entries {
			fmt.Fprintf(&b, "%s\t%s\t%s\t%s", when(e.At), e.Status, e.Title, versions(e.From, e.To))
			if e.Detail != "" {
				fmt.Fprintf(&b, "\t%s", strings.Join(strings.Fields(e.Detail), " "))
			}
			b.WriteByte('\n')
		}
		show(raw, b.String())
	case "skip":
		if *back {
			if err := a.ask("POST", "/api/skip/back", asked{Key: names[0]}, nil); err != nil {
				return fail(exitRefused, err)
			}
			show(agreed, "The version is offered again.\n")
			return 0
		}
		if err := a.ask("POST", "/api/skip", asked{Key: names[0]}, nil); err != nil {
			return fail(exitRefused, err)
		}
		show(agreed, "This version is passed over. The next one is offered again.\n")
	case "policy":
		var ps []Program
		if err := a.ask("GET", "/api/programs", nil, &ps); err != nil {
			return fail(exitRefused, err)
		}
		s, _, err := a.state()
		if err != nil {
			return fail(exitRefused, err)
		}
		// The page offers the choice on a program that has one, and on an update.
		if !slices.ContainsFunc(ps, func(p Program) bool { return p.Key == names[0] && p.Way != "" }) && !slices.ContainsFunc(s.Updates, func(u Waiting) bool { return u.Key == names[0] }) {
			return fail(exitWrong, fmt.Errorf("There is no program with the key %q whose way of updating is for one to choose: \"patchbreech home programs\" prints that way after each one that has it.", names[0]))
		}
		if err := a.ask("POST", "/api/policy", asked{Key: names[0], Way: names[1]}, nil); err != nil {
			return fail(exitRefused, err)
		}
		show(agreed, names[1]+"\t"+names[0]+"\n")
	case "source":
		key := names[0]
		switch {
		case *drop:
			if err := a.ask("POST", "/api/source/drop", asked{Key: key}, nil); err != nil {
				return fail(exitRefused, err)
			}
			show(agreed, "The update source is forgotten.\n")
		case len(names) == 1:
			var ps []Program
			if err := a.ask("GET", "/api/programs", nil, &ps); err != nil {
				return fail(exitRefused, err)
			}
			i := slices.IndexFunc(ps, func(p Program) bool { return p.Key == key })
			if i < 0 {
				return fail(exitWrong, fmt.Errorf("There is no program with the key %q: \"patchbreech home programs\" lists them.", key))
			}
			raw, _ := json.Marshal(map[string]any{"key": key, "source": ps[i].Source, "sourceable": ps[i].Sourceable})
			words := "Its updates come from where it was installed from: it takes no update source.\n"
			switch {
			case ps[i].Source != "":
				words = ps[i].Source + "\n"
			case ps[i].Sourceable:
				words = "No update source is kept for it. Name the address of its publisher's download page after the key to look at one.\n"
			}
			show(raw, words)
		default:
			var raw json.RawMessage
			if err := a.ask("POST", "/api/source", asked{Key: key, Address: names[1]}, &raw); err != nil {
				return fail(exitRefused, err)
			}
			var found Found
			json.Unmarshal(raw, &found)
			words := fmt.Sprintf("version found: %s\ninstalled: %s\n", found.Version, found.Installed)
			if found.Signer != "" {
				words += "a download is installed only when it is signed by " + strings.TrimSuffix(found.Signer, ".") + "\n"
			} else {
				words += "a download is installed only when it has the checksum GitHub keeps of it\n"
			}
			if *keep {
				if err := a.ask("POST", "/api/source/keep", asked{Key: key, Address: names[1]}, nil); err != nil {
					return fail(exitRefused, err)
				}
				words += "kept as the update source\n"
			}
			show(raw, words)
		}
	case "restart":
		if err := a.ask("POST", "/api/restart", asked{}, nil); err != nil {
			return fail(exitRefused, err)
		}
		show(agreed, "The computer restarts in a minute.\n")
	case "notifications":
		if len(names) == 1 {
			if err := a.ask("POST", "/api/tell", asked{Tell: names[0]}, nil); err != nil {
				return fail(exitRefused, err)
			}
		}
		s, raw, err := a.state()
		if err != nil {
			return fail(exitRefused, err)
		}
		show(part(raw, "tell"), map[string]string{"action": "action: only what needs you\n", "all": "all: every installation as well\n", "off": "off\n"}[s.Tell]+map[bool]string{true: "This system has no icon to show a notification by.\n"}[s.Tell == ""])
	case "setup":
		if err := a.ask("POST", "/api/setup", asked{}, nil); err != nil {
			return fail(exitRefused, err)
		}
		s, raw, err := a.state()
		if err != nil {
			return fail(exitRefused, err)
		}
		show(raw, "Set up: from now on updates are installed as the schedule says.\n"+statusWords(s))
	case "leftovers":
		s, raw, err := a.state()
		if err != nil {
			return fail(exitRefused, err)
		}
		if !*keep && !*remove {
			var b strings.Builder
			for _, l := range s.Left {
				for _, f := range l.Folders {
					fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%d files\n", l.Key, l.Title, f.Path, size(f.Size), f.Files)
				}
			}
			show(part(raw, "left"), b.String())
			return 0
		}
		i := slices.IndexFunc(s.Left, func(l Left) bool { return l.Key == names[0] })
		if i < 0 {
			return fail(exitWrong, fmt.Errorf("Nothing is listed that a program with the key %q left behind: \"patchbreech home leftovers\" lists what there is.", names[0]))
		}
		if *keep {
			if err := a.ask("POST", "/api/left/keep", asked{Key: names[0]}, nil); err != nil {
				return fail(exitRefused, err)
			}
			show(agreed, "It stays, and is listed no more.\n")
			return 0
		}
		paths := names[1:]
		if len(paths) == 0 {
			for _, f := range s.Left[i].Folders {
				paths = append(paths, f.Path)
			}
		}
		if err := a.ask("POST", "/api/left/delete", asked{Key: names[0], Keys: paths}, nil); err != nil {
			return fail(exitRefused, err)
		}
		show(agreed, fmt.Sprintf("deleted: %d folders\n", len(paths)))
	case "stop":
		s, _, err := a.state()
		if err != nil {
			return fail(exitRefused, err)
		}
		if s.Removal != nil {
			if err := a.ask("POST", "/api/uninstall/cancel", asked{}, nil); err != nil {
				return fail(exitRefused, err)
			}
			show(agreed, "The uninstall of "+s.Removing+" is canceled.\n")
			return 0
		}
		if err := a.ask("POST", "/api/stop", asked{}, nil); err != nil {
			return fail(exitRefused, err)
		}
		show(agreed, "The installation stops after the update it is on.\n")
	case "check":
		before, _, err := a.state()
		if err != nil {
			return fail(exitRefused, err)
		}
		if err := a.ask("POST", "/api/check", asked{}, nil); err != nil {
			return fail(exitRefused, err)
		}
		done := func(s State) bool { return *noWait || !s.Looking && s.Looked.After(before.Looked) }
		s, raw, err := a.until(ctx, wait, done)
		if err != nil {
			return fail(exitRefused, err)
		}
		show(raw, statusWords(s))
	case "install":
		if *at == "off" {
			if *all || *security || len(names) > 0 {
				return fail(exitWrong, errors.New("--at off takes the planned time back and names no updates."))
			}
			if err := a.ask("POST", "/api/once", asked{}, nil); err != nil {
				return fail(exitRefused, err)
			}
			show(agreed, "No time is planned.\n")
			return 0
		}
		s, _, err := a.state()
		if err != nil {
			return fail(exitRefused, err)
		}
		keys, err := chosen(s, *all, *security, names)
		if errors.Is(err, errNothing) {
			show(json.RawMessage(`{"keys":[],"state":{},"done":true}`), err.Error()+"\n")
			return 0
		}
		if err != nil {
			return fail(exitWrong, err)
		}
		if *at != "" {
			t, err := typedTime(*at)
			if err != nil {
				return fail(exitWrong, err)
			}
			if err := a.ask("POST", "/api/once", asked{Keys: keys, At: &t}, nil); err != nil {
				return fail(exitRefused, err)
			}
			raw, _ := json.Marshal(Once{At: t, Keys: keys})
			show(raw, fmt.Sprintf("planned for %s: %d updates\n", when(t), len(keys)))
			return 0
		}
		if err := a.ask("POST", "/api/install", asked{Keys: keys}, nil); err != nil {
			return fail(exitRefused, err)
		}
		s, raw, err := a.until(ctx, wait, func(s State) bool { return *noWait || s.Work != nil && s.Work.Done })
		if err != nil {
			return fail(exitRefused, err)
		}
		words, every := workWords(s.Work)
		show(part(raw, "work"), words)
		if !*noWait && !every {
			return exitNotAll
		}
	case "uninstall", "reinstall", "rollback":
		// What the history calls a good end of each.
		good := map[string]string{"uninstall": "removed", "reinstall": "reinstalled", "rollback": "rolledback"}[what]
		// The history is written before the service says it is done, and
		// its newest entry comes first.
		var before, got struct {
			Entries []Entry
			All     int
		}
		if err := a.ask("GET", "/api/history", nil, &before); err != nil {
			return fail(exitRefused, err)
		}
		if err := a.ask("POST", "/api/"+what, asked{Key: names[0]}, nil); err != nil {
			return fail(exitRefused, err)
		}
		if *noWait {
			show(agreed, "It begins.\n")
			return 0
		}
		if _, _, err := a.until(ctx, wait, func(s State) bool { return s.Removing == "" }); err != nil {
			return fail(exitRefused, err)
		}
		if err := a.ask("GET", "/api/history", nil, &got); err != nil {
			return fail(exitRefused, err)
		}
		if len(got.Entries) == 0 || got.Entries[0].Why != what || got.All == before.All && got.Entries[0].At.Equal(first(before.Entries).At) {
			return fail(exitNotAll, errors.New("The history holds nothing about it: \"patchbreech home programs\" says whether it is still there."))
		}
		e := got.Entries[0]
		raw, _ := json.Marshal(e)
		show(raw, e.Status+"\t"+e.Title+"\t"+e.Detail+"\n")
		if e.Status != good {
			return exitNotAll
		}
	}
	return 0
}
