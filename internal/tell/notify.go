// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package tell

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// Notifier tells the services of one instance about its runs. The zero
// value, and one with no address, tells nobody.
type Notifier struct {
	// Beat, when set, is called while a report waits to go out, so that a
	// health check does not take the wait for a scheduler that stopped.
	Beat func()

	senders   []sender
	template  *template.Template
	when      string // "always", "changes" or "failures"
	each      bool
	tag, host string
	skipTitle bool
	delay     time.Duration
	noStart   bool
	porcelain string
	out       io.Writer
}

// delayMost bounds the wait before sending, so that a number typed wrong
// does not stop the schedule for good.
const delayMost = time.Hour

// Flags adds the options to the command's flags. Call what it returns once
// they have been parsed.
func Flags() func() (*Notifier, error) {
	file := flag.String("notify-file", environ.Get("NOTIFY_FILE", ""), "a file that lists where to send a message about each run (a chat, mail, a web address and so on), one address on each line; \"-\" reads one address from standard input")
	tmpl := flag.String("notify-template", environ.Get("NOTIFY_TEMPLATE", ""), "a file that says how the message is worded, written as a Go template")
	when := flag.String("notify-when", environ.Get("NOTIFY_WHEN", "changes"), "which runs send a message: always, changes (something was updated, is waiting or failed) or failures")
	each := flag.Bool("notify-each", environ.Bool("NOTIFY_EACH"), "send a separate message for each container, not one for the whole run")
	tag := flag.String("notify-title-tag", environ.Get("NOTIFY_TITLE_TAG", ""), "a word put at the start of each message's title, such as the name of a site, when several machines send to one place")
	host := flag.String("notify-hostname", environ.Get("NOTIFY_HOSTNAME", ""), "the machine name to show in each message's title, when the system's own name is not the one wanted")
	skip := flag.Bool("notify-skip-title", environ.Bool("NOTIFY_SKIP_TITLE"), "send messages without a title")
	delay := flag.Int("notify-delay", environ.Int("NOTIFY_DELAY", 0), "how many seconds to wait after a run before sending its message")
	quiet := flag.Bool("notify-no-startup", environ.Bool("NOTIFY_NO_STARTUP"), "do not send the message that says the scheduled updater has started")
	porcelain := flag.String("porcelain", environ.Get("PORCELAIN", ""), "also print each run's result in a form another program can read: v1 (one line for each container) or json; the log then goes to standard error")
	format := flag.String("log-format", environ.Get("LOG_FORMAT", "text"), "how each log line is written: text or json")
	return func() (*Notifier, error) {
		if err := logs.SetFormat(*format); err != nil {
			return nil, err
		}
		n := &Notifier{when: *when, each: *each, tag: *tag, host: *host, skipTitle: *skip, noStart: *quiet, porcelain: *porcelain, out: os.Stdout,
			delay: min(time.Duration(max(*delay, 0))*time.Second, delayMost)}
		switch n.porcelain {
		case "":
		case "v1", "json":
			logs.ToStandardError()
		default:
			return nil, fmt.Errorf("--porcelain is v1 or json, not %q", n.porcelain)
		}
		switch n.when {
		case "always", "changes", "failures":
		default:
			return nil, fmt.Errorf("--notify-when is always, changes or failures, not %q", n.when)
		}
		// Watchtower's tag for the subject of its mail is the word that
		// begins the title here.
		if n.tag == "" {
			n.tag = strings.Trim(os.Getenv("WATCHTOWER_NOTIFICATION_EMAIL_SUBJECTTAG"), "[] ")
		}
		if n.host == "" {
			n.host, _ = os.Hostname()
		}
		text := defaultTemplate
		if *tmpl != "" {
			b, err := readBounded(*tmpl)
			if err != nil {
				return nil, fmt.Errorf("the notification template cannot be read: %w", err)
			}
			text = b
		}
		t, err := parseTemplate(text)
		if err != nil {
			return nil, fmt.Errorf("the notification template is not a Go template: %w", err)
		}
		n.template = t

		if err := n.addresses(*file); err != nil {
			return nil, err
		}
		return n, nil
	}
}

func readBounded(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 64<<10+1))
	if err == nil && len(b) > 64<<10 {
		err = errors.New("it is longer than 64 KB")
	}
	return string(b), err
}

// addresses reads the file of --notify-file and the older Watchtower
// settings.
func (n *Notifier) addresses(file string) error {
	direct := ""
	if strings.Contains(file, "://") {
		if hostos.WasTyped("notify-file") {
			return hostos.TypedSecret("A notification address", "--notify-file", "--notify-file, naming a file that holds it,")
		}
		hostos.WarnSecretGiven("a notification address", "PATCHBREECH_NOTIFY_FILE, naming a file")
		direct, file = file, ""
	}
	text, _, err := hostos.SecretFrom("the notification addresses", "--notify-file", direct, file, os.Stdin)
	if err != nil {
		return err
	}
	if n.senders, err = parseAddresses(text); err != nil {
		return fmt.Errorf("the notification addresses: %w", err)
	}
	if file != "" && len(n.senders) == 0 {
		return errors.New("the file of --notify-file holds no address")
	}
	old, err := fromWatchtower(os.Getenv)
	if err != nil {
		return err
	}
	for _, a := range old {
		s, err := parseAddress(a)
		if err != nil {
			return fmt.Errorf("the WATCHTOWER_NOTIFICATION settings: %w", err)
		}
		n.senders = append(n.senders, s)
	}
	if len(n.senders) > 0 {
		var names []string
		for _, s := range n.senders {
			names = append(names, s.service)
		}
		logs.Logf("info", "Using notifications", "services", strings.Join(names, ","))
	}
	return nil
}

func (n *Notifier) title() string {
	if n.skipTitle {
		return ""
	}
	t := "patchbreech updates"
	if n.host != "" {
		t += " on " + n.host
	}
	if n.tag != "" {
		t = "[" + n.tag + "] " + t
	}
	return t
}

// send gives one message to every service at once. One that fails is said in
// the log, by its service's name, and stops neither the others nor the run.
func (n *Notifier) send(ctx context.Context, m message) {
	var wg sync.WaitGroup
	for _, s := range n.senders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// A signal that stops the program leaves a report half a minute.
			sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
			defer cancel()
			stop := context.AfterFunc(ctx, func() { time.AfterFunc(30*time.Second, cancel) })
			defer stop()
			if err := s.send(sctx, m); err != nil {
				logs.Logf("error", "A notification was not sent", "service", s.service, "why", err.Error())
			}
		}()
	}
	wg.Wait()
}

// Started says that a scheduled instance has begun, unless that is switched
// off or only failures are to be told.
func (n *Notifier) Started(ctx context.Context, version, next string) {
	if n.noStart || n.when == "failures" || len(n.senders) == 0 {
		return
	}
	n.send(ctx, message{title: n.title(), body: "patchbreech " + version + " started. First run " + next + ".", level: "info"})
}

// Ran is called at the end of a run: it prints it for a program when that
// was asked for, and tells the services.
func (n *Notifier) Ran(ctx context.Context, r *Report) {
	r.Host = n.host
	if n.porcelain != "" {
		if err := Porcelain(n.out, n.porcelain, r); err != nil {
			logs.Logf("error", "The run could not be printed", "why", err.Error())
		}
	}
	if len(n.senders) == 0 {
		return
	}
	var messages []message
	for _, part := range n.parts(r) {
		level := "info"
		if len(part.Stale()) > 0 {
			level = "warning"
		}
		if len(part.Failed()) > 0 {
			level = "error"
		}
		d := templateData{Title: n.title(), Host: n.host, Report: part}
		body, err := render(n.template, d)
		if err != nil {
			// The template's own words are the reader's to see; the report
			// is still told, in the default form.
			logs.Logf("error", "The notification template failed, so the default message is sent", "why", err.Error())
			t, _ := parseTemplate(defaultTemplate)
			if body, err = render(t, d); err != nil {
				logs.Logf("error", "The message could not be made", "why", err.Error())
				continue
			}
		}
		// A template that writes nothing says there is nothing to tell.
		if body != "" {
			messages = append(messages, message{title: n.title(), body: body, level: level})
		}
	}
	if len(messages) == 0 {
		return
	}
	for until := time.Now().Add(n.delay); ctx.Err() == nil && time.Now().Before(until); {
		n.beat()
		select {
		case <-ctx.Done():
		case <-time.After(min(time.Until(until), 30*time.Second)):
		}
	}
	for _, m := range messages {
		n.beat()
		n.send(ctx, m)
	}
}

func (n *Notifier) beat() {
	if n.Beat != nil {
		n.Beat()
	}
}

// parts is what to tell of a run: nothing, the whole, or with --notify-each
// a report of its own for every container there is something to say about.
func (n *Notifier) parts(r *Report) []*Report {
	failed := len(r.Failed()) > 0
	changed := failed || len(r.Updated()) > 0 || len(r.Stale()) > 0
	switch {
	case n.when == "failures" && !failed, n.when == "changes" && !changed:
		return nil
	case !n.each:
		return []*Report{r}
	}
	var out []*Report
	for _, c := range r.Containers {
		if c.State == Failed || n.when != "failures" && (c.State == Updated || c.State == Stale) {
			out = append(out, &Report{When: r.When, Host: r.Host, Containers: []Container{c}})
		}
	}
	if len(out) == 0 && n.when == "always" {
		return []*Report{r}
	}
	return out
}
