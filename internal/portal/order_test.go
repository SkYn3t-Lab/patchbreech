// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestDevicesTakeTheirTurnInTheOrderOfTags(t *testing.T) {
	all := func() []Device {
		return []Device{
			{Name: "zz-server", Tags: []string{"server"}}, {Name: "spare"}, {Name: "agent-b", Tags: []string{"agent"}},
			{Name: "both", Tags: []string{"agent", "server"}}, {Name: "agent-a", Tags: []string{"agent"}},
		}
	}
	for _, c := range []struct {
		order         []string
		rollout, want string
	}{
		{nil, "", "agent-a 0, agent-b 0, both 0, spare 0, zz-server 0"},
		{nil, "canary", "agent-a 0, agent-b 1, both 1, spare 1, zz-server 1"},
		{nil, "serial", "agent-a 0, agent-b 1, both 2, spare 3, zz-server 4"},
		{[]string{"server", "agent"}, "", "both 0, zz-server 0, agent-a 1, agent-b 1, spare 2"},
		{[]string{"server", "agent"}, "canary", "both 0, zz-server 1, agent-a 2, agent-b 2, spare 3"},
		{[]string{"server", "agent"}, "serial", "both 0, zz-server 1, agent-a 2, agent-b 3, spare 4"},
		// A tag nobody has takes no turn, so that the first one still begins.
		{[]string{"nobody", "agent"}, "", "agent-a 0, agent-b 0, both 0, spare 1, zz-server 1"},
	} {
		devices := all()
		var got []string
		for i, turn := range (&Job{Order: c.order, Rollout: c.rollout}).inTurn(devices) {
			got = append(got, fmt.Sprint(devices[i].Name, " ", turn))
		}
		if s := strings.Join(got, ", "); s != c.want {
			t.Errorf("%v %q:\n got %s\nwant %s", c.order, c.rollout, s, c.want)
		}
	}
}

// The server is updated first, its report lets go of the update of the
// agent, and only then is the agent's device handed its work.
func TestTheServerFirstAndThenItsAgent(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	agent, server := newHoldDevice(t, s, "a-web"), newHoldDevice(t, s, "z-siem")
	for name, d := range map[string]*holdDevice{"siem-agent": agent, "siem-server": server} {
		if err := s.p.SaveTag("test", Tag{Name: name}); err != nil {
			t.Fatal(err)
		}
		if err := s.p.SetDeviceTags("test", d.id, []string{name}); err != nil {
			t.Fatal(err)
		}
	}
	const agentUpdate = `{"provider":"apt","name":"siem-agent","current":"4.14.10-1","target":"4.14.12-1"}`
	siemReport(t, agent, "a-web", agentUpdate, "")
	siemReport(t, server, "z-siem", `{"provider":"apt","name":"siem-manager","current":"4.14.10-1","target":"4.14.12-1"}`, `,"software":[{"kind":"apt","name":"siem-manager","version":"4.14.10-1"}]`)
	if err := s.p.SaveHold("ann", model.Hold{Pattern: "siem-agent", Tag: "siem-agent", LimitName: "siem-manager", LimitDevice: server.id}); err != nil {
		t.Fatal(err)
	}
	job := func(title string, order ...string) *Job {
		return &Job{Title: title, Tags: []string{"siem-agent", "siem-server"}, Select: model.Selection{Mode: "all"}, When: "now", Reboot: "never", Enabled: true, Order: order}
	}
	for want, order := range map[string][]string{"does not exist": {"siem-server", "nowhere"}, "twice": {"siem-server", "siem-server"}} {
		if err := s.p.SaveJob("ann", job("Refused", order...)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the order %v: %v", order, err)
		}
	}
	if err := s.p.SaveJob("ann", job("Update the lot", "siem-server", "siem-agent")); err != nil {
		t.Fatal(err)
	}
	work := func(d *holdDevice) []model.Task {
		t.Helper()
		got, err := s.p.Poll(d.id, d.secret, model.Caps{Root: true})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := work(agent); len(got) != 0 {
		t.Fatalf("the agent's device has work before the server's is done: %+v", got)
	}
	first := work(server)
	if len(first) != 1 {
		t.Fatal("the server's device has no work")
	}
	siemReport(t, server, "z-siem", "", `,"software":[{"kind":"apt","name":"siem-manager","version":"4.14.12-1"}]`)
	if err := s.p.Finish(server.id, server.secret, first[0].ID, "done", nil); err != nil {
		t.Fatal(err)
	}
	then := work(agent)
	if len(then) != 1 {
		t.Fatal("the agent's device has no work after the server's was done")
	}
	for _, step := range then[0].Steps {
		if step.Select == nil {
			continue
		}
		if chosen, _, left := step.Select.Pick([]model.Update{{Provider: "apt", Name: "siem-agent", Current: "4.14.10-1", Target: "4.14.12-1"}}); len(chosen) != 1 {
			t.Errorf("the agent is still held: %v, %+v", left, step.Select)
		}
	}
}

func TestAnOrderIsTypedShownAndKeepsItsTags(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	newHoldDevice(t, s, "web-a")
	for _, name := range []string{"first", "second"} {
		if err := s.p.SaveTag("test", Tag{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	admin := s.account("the-admin", "admin")
	admin.post("/jobs", url.Values{"title": {"In order"}, "tag": {"first", "second"}, "mode": {"all"}, "when": {"recurring"}, "cron": {"0 3 * * *"}, "reboot": {"never"}, "order": {" second ,first,"}})
	var id string
	for _, j := range s.p.jobs {
		if j.Title == "In order" {
			id = j.ID
			if !slices.Equal(j.Order, []string{"second", "first"}) {
				t.Errorf("the order is %v", j.Order)
			}
		}
	}
	if _, page := admin.get("/jobs/" + id); id == "" || !strings.Contains(page, "in this order of tags: second, then first, then the rest") {
		t.Error("the job's page does not say the order")
	}
	if err := s.p.DeleteTag("ann", "first"); err == nil || !strings.Contains(err.Error(), "In order") {
		t.Errorf("a tag an order needs was deleted: %v", err)
	}
}
