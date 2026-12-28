// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// A webhook is an address the portal calls when something happens: a
// program's, or a channel of a chat tool.
//
// The address of a chat's webhook lets whoever has it post there, so it is a
// secret, and it is kept as every secret is: in a file, in a folder the
// portal is started with (--webhook-secrets). The database and the page have
// the file's name. That also decides who can point the portal at an address
// at all: whoever can write to that folder, and nobody on a page.
//
// What is to be sent waits with its webhook, in the order it happened, and
// is kept, so it is sent after a restart as well. A webhook whose address
// does not answer is tried again later and later, and its calls wait for a
// day at most.

const (
	webhooksMost = 20
	// callsMost is how many calls wait for one webhook; of more the oldest
	// go. callsKept is how long one waits, and callTime how long an address
	// has to answer.
	callsMost = 100
	callsKept = 24 * time.Hour
	callTime  = 10 * time.Second
	// freshFor is how long new critical updates are gathered, so that a
	// package that is new on a hundred devices is one call.
	freshFor = time.Minute
)

// callPauses is how long a webhook rests after each failure in a row; the
// last stands for every one after it.
var callPauses = []time.Duration{10 * time.Second, time.Minute, 10 * time.Minute, time.Hour}

// The forms a call can have.
const (
	formJSON  = "json"
	formChat  = "chat"
	formTeams = "teams"
)

type webhookForm struct{ ID, Name string }

// A program gets everything as JSON, a chat a line of text with a link.
var webhookForms = []webhookForm{
	{formJSON, "a program"},
	{formChat, "Slack or Mattermost"},
	{formTeams, "Microsoft Teams"},
}

// What a webhook can be told of.
const (
	onStarted   = "job.started"
	onFinished  = "job.finished"
	onWaiting   = "job.waiting"
	onCritical  = "update.critical"
	onLate      = "fix.late"
	onAttention = "attention"
	onDevice    = "device.added"
	onPaused    = "signin.paused"
	onTest      = "test"
)

type webhookEvent struct{ ID, Label string }

var webhookEvents = []webhookEvent{
	{onStarted, "a job or a policy has started"},
	{onFinished, "a job or a policy has finished on every device, cleanly or not"},
	{onWaiting, "a job or a policy waits for somebody's approval"},
	{onCritical, "a security update is newly pending that is rated critical or fixes what attackers are known to use, or attackers begin to use what a pending one fixes"},
	{onLate, "more security fixes are past their deadline than an hour before"},
	{onAttention, "updating stopped somewhere: a device is silent or could not be checked, an update waits too long, a policy or a check does not do its work"},
	{onDevice, "a device was added"},
	{onPaused, "sign-ins were paused after too many failures"},
}

// Webhook is one address that is called, by the name of its file.
type Webhook struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	File   string   `json:"file"`
	Form   string   `json:"form"`
	Events []string `json:"events"`
	Off    bool     `json:"off,omitempty"`
	// Base is the portal's address as the browser that made the webhook
	// knew it, for the links.
	Base string    `json:"base,omitempty"`
	By   string    `json:"by,omitempty"`
	Made time.Time `json:"made"`

	// Waiting is what is still to be sent, the oldest first. Failed is how
	// often in a row the address did not take a call, and Next when it is
	// tried again.
	Waiting []webhookCall `json:"waiting,omitempty"`
	Failed  int           `json:"failed,omitempty"`
	Next    time.Time     `json:"next,omitzero"`
	// Last is when the address was last called, and Said what came of it:
	// empty when the call was taken.
	Last time.Time `json:"last,omitzero"`
	Said string    `json:"said,omitempty"`
}

// webhookCall is one thing that happened, on its way to one webhook.
type webhookCall struct {
	ID    string          `json:"id"`
	Event string          `json:"event"`
	At    time.Time       `json:"at"`
	Text  string          `json:"text"`
	Link  string          `json:"link,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// hooking is what the portal remembers for its webhooks while it runs.
type hooking struct {
	folder string
	// fresh is the critical updates that are new, by what they are, with
	// the devices they wait on, since when they are gathered.
	fresh map[string]*freshUpdate
	since time.Time
	// looked is when what needs attention was last looked at, late how many
	// fixes were past their deadline at lateAt, and pausedAt when sign-ins
	// were last said to be paused.
	looked   time.Time
	lateAt   time.Time
	late     int
	pausedAt time.Time
}

type freshUpdate struct {
	Kind      string   `json:"kind"`
	Name      string   `json:"name"`
	Version   string   `json:"version"`
	Severity  string   `json:"severity,omitempty"`
	Exploited bool     `json:"exploited"`
	CVEs      []string `json:"vulnerabilities,omitempty"`
	Devices   int      `json:"devices"`
	// Named is some of the devices.
	Named []string `json:"some_devices"`
}

// fits tidies a webhook and says what is wrong with it.
func (w *Webhook) fits() error {
	w.Name, w.File = text.Clip(strings.Join(strings.Fields(w.Name), " "), 80), strings.TrimSpace(w.File)
	if w.Form == "" {
		w.Form = formJSON
	}
	switch {
	case w.Name == "":
		return errors.New("give the webhook a name")
	case !secretNameForm.MatchString(w.File):
		return errors.New("name the file that holds the address: a file's name alone, such as chat-webhook, in the folder the portal was started with (--webhook-secrets). The address itself is never typed here")
	case !slices.ContainsFunc(webhookForms, func(f webhookForm) bool { return f.ID == w.Form }):
		return errors.New("a webhook is for json, chat or teams")
	case len(w.Events) == 0:
		return errors.New("choose at least one thing the webhook is told of")
	}
	kept := []string{}
	for _, e := range webhookEvents {
		if slices.Contains(w.Events, e.ID) {
			kept = append(kept, e.ID)
		}
	}
	for _, e := range w.Events {
		if !slices.Contains(kept, e) {
			return errors.New("there is nothing called " + strconv.Quote(text.Clip(e, 40)) + " that a webhook is told of")
		}
	}
	w.Events = kept
	return nil
}

// SaveWebhook makes a webhook, or changes the one with its ID. What waits
// for it stays, and goes to the address as it is now.
func (p *Portal) SaveWebhook(who string, w Webhook) (Webhook, error) {
	if err := w.fits(); err != nil {
		return w, err
	}
	p.mu.Lock()
	defer p.done()
	at := slices.IndexFunc(p.Webhooks, func(have Webhook) bool { return have.ID == w.ID })
	if w.ID != "" && at < 0 {
		return w, errDenied
	}
	if slices.ContainsFunc(p.Webhooks, func(have Webhook) bool { return have.ID != w.ID && strings.EqualFold(have.Name, w.Name) }) {
		return w, errors.New("there is a webhook called " + strconv.Quote(w.Name) + " already")
	}
	all := slices.Clone(p.Webhooks)
	if at < 0 {
		if len(all) >= webhooksMost {
			return w, fmt.Errorf("a portal has at most %d webhooks", webhooksMost)
		}
		w.ID, w.By, w.Made = newSecret(6), who, time.Now()
		w.Waiting, w.Failed, w.Next, w.Last, w.Said = nil, 0, time.Time{}, time.Time{}, ""
		all = append(all, w)
		p.note(who, "Made the webhook "+strconv.Quote(w.Name))
	} else {
		was := all[at]
		w.By, w.Made, w.Waiting, w.Last, w.Said = was.By, was.Made, was.Waiting, was.Last, was.Said
		w.Failed, w.Next = 0, time.Time{}
		if w.Base == "" {
			w.Base = was.Base
		}
		if w.Off {
			w.Waiting = nil
		}
		all[at] = w
		p.note(who, "Changed the webhook "+strconv.Quote(w.Name))
	}
	p.Webhooks = all
	return w, p.save()
}

// DeleteWebhook forgets a webhook and what waits for it.
func (p *Portal) DeleteWebhook(who, id string) error {
	p.mu.Lock()
	defer p.done()
	at := slices.IndexFunc(p.Webhooks, func(w Webhook) bool { return w.ID == id })
	if at < 0 {
		return errDenied
	}
	p.note(who, "Deleted the webhook "+strconv.Quote(p.Webhooks[at].Name))
	p.Webhooks = slices.Concat(p.Webhooks[:at], p.Webhooks[at+1:])
	return p.save()
}

// TestWebhook sends a webhook a call that says it is a test, at once, and
// returns what came of it.
func (p *Portal) TestWebhook(ctx context.Context, who, id string) error {
	p.mu.Lock()
	at := slices.IndexFunc(p.Webhooks, func(w Webhook) bool { return w.ID == id })
	if at < 0 {
		p.done()
		return errDenied
	}
	w := p.Webhooks[at]
	folder := p.hooks.folder
	p.note(who, "Sent a test to the webhook "+strconv.Quote(w.Name))
	p.done()
	said, _, err := sendCall(ctx, folder, w, webhookCall{ID: newSecret(12), Event: onTest, At: time.Now(), Text: "This is a test: patchbreech can reach this webhook.", Link: linkTo(w.Base, "/")})
	p.saved(func() {
		p.mu.Lock()
		defer p.done()
		if at := slices.IndexFunc(p.Webhooks, func(w Webhook) bool { return w.ID == id }); at >= 0 {
			all := slices.Clone(p.Webhooks)
			all[at].Last, all[at].Said = time.Now(), said
			if err == nil {
				all[at].Failed, all[at].Next = 0, time.Time{}
			}
			p.Webhooks = all
			p.save()
		}
	})
	return err
}

// told says whether any webhook is told of something. Callers hold the lock.
func (p *Portal) told(event string) bool {
	return slices.ContainsFunc(p.Webhooks, func(w Webhook) bool { return !w.Off && slices.Contains(w.Events, event) })
}

// tell gives everybody who asked for it something that happened. path is the
// page about it. Callers hold the lock.
func (p *Portal) tell(event, what, path string, data any) {
	p.tellTo(event, what, path, data, nil)
}

// tellTo is tell, and also gives it to the webhooks with the IDs in chosen,
// whatever they are told of otherwise. Each gets it once. Callers hold the
// lock.
func (p *Portal) tellTo(event, what, path string, data any, chosen []string) {
	if !p.told(event) && !slices.ContainsFunc(p.Webhooks, func(w Webhook) bool { return !w.Off && slices.Contains(chosen, w.ID) }) {
		return
	}
	b, err := json.Marshal(data)
	if err != nil {
		return
	}
	all := slices.Clone(p.Webhooks)
	for i := range all {
		w := &all[i]
		if w.Off || !slices.Contains(w.Events, event) && !slices.Contains(chosen, w.ID) {
			continue
		}
		w.Waiting = append(slices.Clone(w.Waiting), webhookCall{ID: newSecret(12), Event: event, At: time.Now().UTC(), Text: what, Link: linkTo(w.Base, path), Data: b})
		if n := len(w.Waiting) - callsMost; n > 0 {
			w.Waiting = w.Waiting[n:]
			logs.Logf("warn", "More calls wait for a webhook than are kept, so the oldest was dropped", "webhook", w.Name)
		}
	}
	p.Webhooks = all
	p.save()
}

func linkTo(base, path string) string {
	if base == "" {
		return ""
	}
	return base + path
}

// webhookFile reads what a webhook's file says: the address on its first
// line, and on its second, if there is one, the secret calls are signed with.
func webhookFile(folder, name string) (address string, secret []byte, err error) {
	if folder == "" {
		return "", nil, errors.New("the portal was started without a folder of webhook addresses: start it with --webhook-secrets")
	}
	if !secretNameForm.MatchString(name) {
		return "", nil, errors.New("the webhook names no file for its address")
	}
	f, err := os.Open(filepath.Join(folder, name))
	if err != nil {
		return "", nil, fmt.Errorf("the file %s is not in the folder of webhook addresses, or cannot be read", name)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, hostos.SecretMost))
	if err != nil {
		return "", nil, fmt.Errorf("the file %s cannot be read", name)
	}
	lines := strings.Fields(string(b))
	if len(lines) == 0 {
		return "", nil, fmt.Errorf("the file %s is empty: its first line is the address", name)
	}
	// The address is named in no message: whoever has it can post there.
	u, err := url.Parse(lines[0])
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", nil, fmt.Errorf("the first line of the file %s is no address that begins with https:// or http://", name)
	}
	if len(lines) > 1 {
		packed, ok := strings.CutPrefix(lines[1], "whsec_")
		secret, err = base64.StdEncoding.DecodeString(packed)
		if !ok || err != nil || len(secret) < 24 || len(secret) > 64 {
			return "", nil, fmt.Errorf("the second line of the file %s is no signing secret: whsec_ and then 24 to 64 bytes as Base64", name)
		}
	}
	return lines[0], secret, nil
}

// plainly takes out of a sentence what a chat tool would read as more than
// words: names of devices and jobs are in it, and whoever names a device
// must not be able to call a whole channel or to put a link into it.
func plainly(s string) string {
	return strings.NewReplacer("](", "] (", "@", "@\u200b", "`", "'").Replace(strings.Join(strings.Fields(s), " "))
}

// callBody is a call as its webhook takes it.
func callBody(form string, c webhookCall) ([]byte, error) {
	switch form {
	case formChat:
		say := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(plainly(c.Text))
		if c.Link != "" {
			say += " " + c.Link
		}
		return json.Marshal(map[string]string{"text": say})
	case formTeams:
		card := map[string]any{"$schema": "http://adaptivecards.io/schemas/adaptive-card.json", "type": "AdaptiveCard", "version": "1.2",
			"body": []any{map[string]any{"type": "TextBlock", "text": plainly(c.Text), "wrap": true}}}
		if c.Link != "" {
			card["actions"] = []any{map[string]string{"type": "Action.OpenUrl", "title": "Open in patchbreech", "url": c.Link}}
		}
		return json.Marshal(map[string]any{"type": "message", "attachments": []any{
			map[string]any{"contentType": "application/vnd.microsoft.card.adaptive", "contentUrl": nil, "content": card}}})
	}
	return json.Marshal(struct {
		Event string          `json:"event"`
		At    time.Time       `json:"at"`
		Text  string          `json:"text"`
		Link  string          `json:"link,omitempty"`
		Data  json.RawMessage `json:"data,omitempty"`
	}{c.Event, c.At.UTC(), c.Text, c.Link, c.Data})
}

// signCall is the signature of a call as Standard Webhooks has it.
func signCall(secret []byte, id, stamp string, body []byte) string {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(id + "." + stamp + "."))
	h.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// webhookClient follows no redirect: the address is the one in the file, and
// whoever answers there does not get to name another.
var webhookClient = &http.Client{Timeout: callTime, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// What an address said of a call that it did not take.
var (
	// errRefused: this call will never be taken, and another may.
	errRefused = errors.New("refused")
	// errGone: no call will be taken any more.
	errGone = errors.New("gone")
)

// sendCall makes one call. said is what came of it in words, empty when it
// was taken, and names neither the address nor what the other side wrote.
func sendCall(ctx context.Context, folder string, w Webhook, c webhookCall) (said string, status int, err error) {
	address, secret, err := webhookFile(folder, w.File)
	if err != nil {
		return err.Error(), 0, err
	}
	body, err := callBody(w.Form, c)
	if err != nil {
		return "it could not be written as JSON", 0, errRefused
	}
	ctx, cancel := context.WithTimeout(ctx, callTime)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		err = fmt.Errorf("the address in the file %s cannot be called", w.File)
		return err.Error(), 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "patchbreech/"+version.Version)
	id, stamp := "msg_"+c.ID, strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("webhook-id", id)
	req.Header.Set("webhook-timestamp", stamp)
	if secret != nil {
		req.Header.Set("webhook-signature", signCall(secret, id, stamp, body))
	}
	resp, err := webhookClient.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err // without the address
		}
		err = fmt.Errorf("no answer: %w", err)
		return err.Error(), 0, err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	switch s := resp.StatusCode; {
	case s >= 200 && s < 300:
		return "", s, nil
	case s == http.StatusGone:
		return "it answered 410: nobody listens there any more", s, errGone
	case s >= 300 && s < 400:
		err = fmt.Errorf("it answered %d and sent the portal elsewhere, which is not followed: put the final address into the file", s)
		return err.Error(), s, err
	case s >= 400 && s < 500 && s != http.StatusRequestTimeout && s != http.StatusTooManyRequests && s != http.StatusUnauthorized && s != http.StatusForbidden && s != http.StatusNotFound:
		return fmt.Sprintf("it answered %d to this call", s), s, errRefused
	default:
		err = fmt.Errorf("it answered %d", s)
		return err.Error(), s, err
	}
}

// runWebhooks sends what waits, a second after it happened at most.
func (p *Portal) runWebhooks(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
		p.sendWaiting(ctx, time.Now())
	}
}

// sendWaiting sends the oldest call of each webhook that is due, all at
// once, and keeps what came of it.
func (p *Portal) sendWaiting(ctx context.Context, now time.Time) {
	type sent struct {
		hook, call, said string
		err              error
	}
	p.mu.Lock()
	folder := p.hooks.folder
	var due []Webhook
	if p.down == "" {
		for _, w := range p.Webhooks {
			if !w.Off && len(w.Waiting) > 0 && !now.Before(w.Next) {
				due = append(due, w)
			}
		}
	}
	p.mu.Unlock()
	if len(due) == 0 {
		return
	}
	came := make(chan sent, len(due))
	for _, w := range due {
		go func() {
			said, _, err := sendCall(ctx, folder, w, w.Waiting[0])
			came <- sent{w.ID, w.Waiting[0].ID, said, err}
		}()
	}
	all := make([]sent, len(due))
	for i := range all {
		all[i] = <-came
	}
	if ctx.Err() != nil {
		return // the portal is stopping: what waits is sent when it is back
	}
	p.saved(func() {
		p.mu.Lock()
		defer p.done()
		hooks := slices.Clone(p.Webhooks)
		for _, s := range all {
			at := slices.IndexFunc(hooks, func(w Webhook) bool { return w.ID == s.hook })
			if at < 0 {
				continue
			}
			p.took(&hooks[at], s.call, s.said, s.err, now)
		}
		p.Webhooks = hooks
		p.save()
	})
}

// took keeps what came of a call. Callers hold the lock.
func (p *Portal) took(w *Webhook, call, said string, err error, now time.Time) {
	w.Last, w.Said = now, said
	w.Waiting = slices.DeleteFunc(slices.Clone(w.Waiting), func(c webhookCall) bool {
		old := now.Sub(c.At) > callsKept
		if old && err != nil {
			logs.Logf("error", "A webhook's address took no call for a day, so this one was dropped", "webhook", w.Name, "event", c.Event)
		}
		return old || c.ID == call && (err == nil || errors.Is(err, errRefused))
	})
	switch {
	case err == nil:
		logs.Logf("debug", "Called a webhook", "webhook", w.Name)
		w.Failed, w.Next = 0, time.Time{}
	case errors.Is(err, errRefused):
		logs.Logf("error", "A webhook's address refused a call, which is not sent again", "webhook", w.Name, "why", said)
		w.Failed, w.Next = 0, time.Time{}
	case errors.Is(err, errGone):
		w.Off, w.Waiting, w.Failed, w.Next = true, nil, 0, time.Time{}
		p.note("portal", "Turned the webhook "+strconv.Quote(w.Name)+" off: "+said)
	default:
		w.Next = now.Add(callPauses[min(w.Failed, len(callPauses)-1)])
		w.Failed++
		logs.Logf("warn", "A webhook could not be called and is tried again", "webhook", w.Name, "why", said, "again", w.Next.Format(time.RFC3339))
	}
}

// What follows notices what webhooks are told of.

// tellFinished tells that the last device of a run has ended its work.
// Callers hold the lock.
func (p *Portal) tellFinished(run string) {
	ended, one := p.countRun(run)
	if one == nil {
		return
	}
	j := p.jobs[one.JobID]
	if (j == nil || len(j.TellWebhooks) == 0 && len(j.TellAccounts) == 0) && !p.told(onFinished) {
		return
	}
	states := map[string]int{}
	for _, t := range p.tasks {
		if t.Run == run {
			states[t.State]++
		}
	}
	kind, result := "Job", "done"
	if j != nil {
		kind = j.Kind()
	}
	if ended.done != ended.all {
		result = "not clean"
	}
	p.tellRun(j, onFinished, finishedSaid(kind, one.JobTitle, ended), map[string]any{"job": one.JobID, "title": one.JobTitle, "result": result, "devices": states}, time.Now())
}

// noteFresh gathers the critical updates of a report that the device's list
// did not have before. Callers hold the lock.
func (p *Portal) noteFresh(d *Device, was, now []model.Update) {
	had := map[string]bool{}
	for _, u := range was {
		had[u.Provider+"\x00"+u.Name+"\x00"+u.Target] = true
	}
	if !p.told(onCritical) {
		return
	}
	known := p.known()
	for _, u := range now {
		key := u.Provider + "\x00" + u.Name + "\x00" + u.Target
		if had[key] || !u.Security {
			continue
		}
		attacked := len(exploitedOf(known, u.CVEs)) > 0
		if !attacked && u.Severity != "critical" {
			continue
		}
		if p.hooks.fresh == nil {
			p.hooks.fresh = map[string]*freshUpdate{}
			p.hooks.since = time.Now()
		}
		f := p.hooks.fresh[key]
		if f == nil {
			f = &freshUpdate{Kind: u.Provider, Name: u.Name, Version: u.Target, Severity: u.Severity, Exploited: attacked, CVEs: u.CVEs}
			p.hooks.fresh[key] = f
		}
		f.Devices++
		if len(f.Named) < 10 {
			f.Named = append(f.Named, d.Name)
		}
	}
}

// tellFresh tells of what noteFresh gathered, once a minute has gone by.
// Callers hold the lock.
func (p *Portal) tellFresh(now time.Time) {
	if p.hooks.fresh == nil || now.Sub(p.hooks.since) < freshFor {
		return
	}
	var list []*freshUpdate
	attacked := 0
	for _, f := range p.hooks.fresh {
		list = append(list, f)
		if f.Exploited {
			attacked++
		}
	}
	p.hooks.fresh = nil
	slices.SortFunc(list, func(a, b *freshUpdate) int {
		switch {
		case a.Exploited != b.Exploited:
			return map[bool]int{true: -1, false: 1}[a.Exploited]
		case a.Devices != b.Devices:
			return b.Devices - a.Devices
		}
		return strings.Compare(a.Kind+a.Name, b.Kind+b.Name)
	})
	var parts []string
	for i, f := range list {
		if i == 3 && len(list) > 4 {
			parts = append(parts, fmt.Sprintf("and %d more", len(list)-3))
			break
		}
		parts = append(parts, f.Name+" on "+text.Plural(f.Devices, "device"))
	}
	say := text.Plural(len(list), "critical security update") + map[bool]string{true: " is", false: " are"}[len(list) == 1] + " newly pending: " + strings.Join(parts, ", ") + "."
	if attacked > 0 {
		say += fmt.Sprintf(" %d of them %s what attackers are known to use.", attacked, map[bool]string{true: "fixes", false: "fix"}[attacked == 1])
	}
	total := len(list)
	if len(list) > 20 {
		list = list[:20]
	}
	p.tell(onCritical, say, "/patches", map[string]any{"count": total, "updates": list})
}

// tellExploited tells of the vulnerabilities that attackers were not known to
// use when the list was last read and are now, where a pending update fixes
// them. It is called with no lock held.
func (p *Portal) tellExploited(was, now map[string]bool) {
	p.mu.Lock()
	asked := p.told(onCritical)
	p.mu.Unlock()
	if !asked || was == nil {
		return
	}
	type attacked struct {
		ID      string   `json:"id"`
		Fixes   []string `json:"fixed_by"`
		Waiting int      `json:"devices"`
	}
	var list []attacked
	var parts []string
	for _, v := range p.vulnLines() {
		if now[v.ID] && !was[v.ID] {
			list = append(list, attacked{v.ID, v.Fixes[:min(len(v.Fixes), 10)], v.Waiting})
			parts = append(parts, v.ID+" on "+text.Plural(v.Waiting, "device"))
		}
	}
	if len(list) == 0 {
		return
	}
	if len(parts) > 4 {
		parts = append(parts[:3:3], fmt.Sprintf("and %d more", len(list)-3))
	}
	say := "Attackers are now known to use " + map[bool]string{true: "a vulnerability", false: strconv.Itoa(len(list)) + " vulnerabilities"}[len(list) == 1] +
		" that a pending update fixes: " + strings.Join(parts, ", ") + "."
	total := len(list)
	p.saved(func() {
		p.mu.Lock()
		defer p.done()
		p.tell(onCritical, say, "/vulnerabilities?rated="+ratedExploited, map[string]any{"count": total, "vulnerabilities": list[:min(total, 20)]})
	})
}

// tellAttention tells what is new of what needs attention, as the mail about
// it does, and when more fixes are late than an hour before. It is called
// with no lock held: both read the database.
func (p *Portal) tellAttention(now time.Time) {
	p.mu.Lock()
	since, asked, was := p.hooks.looked, p.told(onAttention), p.hooks.late
	late := p.told(onLate) && now.Sub(p.hooks.lateAt) >= time.Hour
	p.hooks.looked = now
	cfg := p.cfg()
	var jobs []Job
	for _, j := range p.jobs {
		jobs = append(jobs, *j)
	}
	p.mu.Unlock()
	if !asked && !late {
		return
	}
	devices := p.Devices()
	var fresh attention
	if asked && !since.IsZero() {
		fresh = attentionOf(devices, jobs, cfg, now, since)
	}
	count, held := -1, 0
	if late {
		if times, err := p.patchingTimes(devices, 1, now); err == nil {
			count, held = times.late()
		} else {
			logs.Logf("error", "The fixes past their deadline could not be counted", "why", err.Error())
		}
	}
	p.saved(func() {
		p.mu.Lock()
		defer p.done()
		if fresh.fresh() > 0 {
			subject, _ := attentionLetter(fresh, cfg, "")
			p.tell(onAttention, subject+".", "/dashboard", map[string]any{
				"silent": fresh.NewSilent, "unchecked": fresh.NewUnchecked, "stuck": fresh.NewStuck,
				"policies": append([]string{}, fresh.Named...), "checks": append([]string{}, fresh.ChecksNamed...)})
		}
		if count < 0 {
			return
		}
		if !p.hooks.lateAt.IsZero() && count > was {
			say := fmt.Sprintf("%d security fixes are past their deadlines, %d more than when this was last counted.", count, count-was)
			if count == 1 {
				say = "A security fix is past its deadline."
			}
			p.tell(onLate, say, "/patching-times", map[string]any{"late": count, "more": count - was, "held": held})
		}
		p.hooks.late, p.hooks.lateAt = count, now
	})
}

// tellPaused tells that sign-ins are paused, once in ten minutes at most.
// Callers hold the lock.
func (p *Portal) tellPaused(from, who string) {
	now := time.Now()
	if now.Sub(p.hooks.pausedAt) < 10*time.Minute {
		return
	}
	p.hooks.pausedAt = now
	// Whatever was typed as a name is said only when an account has it.
	say, data := "Too many sign-ins failed, the last from "+from, map[string]any{"from": from}
	if a := p.accounts[who]; a != nil {
		say, data["account"] = say+" for the account "+a.Name, a.Name
	}
	p.tell(onPaused, say+". More are refused for a minute.", "/activity", data)
}

// webhookLacks says why a webhook cannot be called now, or nothing, and
// whether its address is one that anybody on the way can read.
func (p *Portal) webhookLacks(w Webhook) (why string, open bool) {
	p.mu.Lock()
	folder := p.hooks.folder
	p.mu.Unlock()
	address, _, err := webhookFile(folder, w.File)
	if err != nil {
		return err.Error(), false
	}
	return "", strings.HasPrefix(address, "http://")
}
