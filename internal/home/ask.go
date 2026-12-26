// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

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
)

// The commands below ask the running service what the page asks it, and
// end: they are the page for a script or an AI assistant. Each takes
// --json, and then prints what the service answered and nothing else.

// asks are those commands.
var asks = []string{"status", "updates", "programs", "history", "schedule", "check", "install", "uninstall", "reinstall", "rollback", "stop"}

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

func askCommand(what string, args []string, defaultFolder string, in io.Reader, out, errs io.Writer, wait time.Duration) int {
	options := flag.NewFlagSet("patchbreech home "+what, flag.ContinueOnError)
	options.SetOutput(errs)
	folder := options.String("state", defaultFolder, "folder the service keeps its things in")
	port := options.Int("port", Port, "port of the page")
	asJSON := options.Bool("json", false, "print what the service answers, as JSON, and nothing else")
	all, security, noWait, set, at := new(bool), new(bool), new(bool), new(string), new(string)
	switch what {
	case "install":
		all = options.Bool("all", false, "every update there is")
		security = options.Bool("security", false, "the security updates alone")
		noWait = options.Bool("no-wait", false, "do not wait for the installation to end")
		at = options.String("at", "", "install them at this time and not now, as 2026-12-31T03:00 in this computer's time; off takes a planned time back")
	case "check", "uninstall", "reinstall", "rollback":
		noWait = options.Bool("no-wait", false, "do not wait for it to end")
	case "schedule":
		set = options.String("set", "", "a file with the schedule to keep from now on, as this command prints it with --json; - is standard input")
	}
	if err := options.Parse(args); err != nil {
		return exitWrong
	}
	fail := func(code int, err error) int {
		if *asJSON {
			json.NewEncoder(out).Encode(map[string]string{"error": err.Error()})
		} else {
			fmt.Fprintln(errs, err.Error())
		}
		return code
	}
	one := what == "uninstall" || what == "reinstall" || what == "rollback"
	if what != "install" && !one && options.NArg() > 0 || one && options.NArg() != 1 {
		return fail(exitWrong, errors.New(map[bool]string{true: "Name one program, by the key that \"patchbreech home programs\" prints.", false: "This command takes no names."}[one]))
	}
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
		if what == "schedule" && *set != "" {
			var b []byte
			if *set == "-" {
				b, err = io.ReadAll(io.LimitReader(in, 1<<20))
			} else {
				b, err = os.ReadFile(*set)
			}
			var s Schedule
			if err == nil {
				d := json.NewDecoder(bytes.NewReader(b))
				d.DisallowUnknownFields()
				err = d.Decode(&s)
			}
			if err != nil {
				return fail(exitWrong, errors.New("The schedule could not be read: "+err.Error()))
			}
			if err := a.ask("POST", "/api/schedule", asked{Schedule: &s}, nil); err != nil {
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
			fmt.Fprintf(&b, "%s\t%s\t%s\n", p.Key, p.Name, p.Version)
		}
		show(raw, b.String())
	case "history":
		var raw json.RawMessage
		if err := a.ask("GET", "/api/history", nil, &raw); err != nil {
			return fail(exitRefused, err)
		}
		var got struct{ Entries []Entry }
		json.Unmarshal(raw, &got)
		var b strings.Builder
		for _, e := range got.Entries {
			fmt.Fprintf(&b, "%s\t%s\t%s\t%s\n", when(e.At), e.Status, e.Title, versions(e.From, e.To))
		}
		show(raw, b.String())
	case "stop":
		s, _, err := a.state()
		if err != nil {
			return fail(exitRefused, err)
		}
		if s.Removal != nil {
			if err := a.ask("POST", "/api/uninstall/cancel", asked{}, nil); err != nil {
				return fail(exitRefused, err)
			}
			show(json.RawMessage(`{"ok":true}`), "The uninstall of "+s.Removing+" is canceled.\n")
			return 0
		}
		if err := a.ask("POST", "/api/stop", asked{}, nil); err != nil {
			return fail(exitRefused, err)
		}
		show(json.RawMessage(`{"ok":true}`), "The installation stops after the update it is on.\n")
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
			if *all || *security || options.NArg() > 0 {
				return fail(exitWrong, errors.New("--at off takes the planned time back and names no updates."))
			}
			if err := a.ask("POST", "/api/once", asked{}, nil); err != nil {
				return fail(exitRefused, err)
			}
			show(json.RawMessage(`{"ok":true}`), "No time is planned.\n")
			return 0
		}
		s, _, err := a.state()
		if err != nil {
			return fail(exitRefused, err)
		}
		keys, err := chosen(s, *all, *security, options.Args())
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
		if err := a.ask("POST", "/api/"+what, asked{Key: options.Arg(0)}, nil); err != nil {
			return fail(exitRefused, err)
		}
		if *noWait {
			show(json.RawMessage(`{"ok":true}`), "It begins.\n")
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
