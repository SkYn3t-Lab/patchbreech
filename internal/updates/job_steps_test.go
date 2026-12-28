// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestALimitOfChangesInOneRun(t *testing.T) {
	us := []model.Update{{Name: "a"}, {Name: "b", Security: true}, {Name: "c"}}
	now, later := atMost("apt", us, 2)
	if got := strings.Join(Names(now), " ") + "|" + strings.Join(Names(later), " "); got != "b a|c" {
		t.Errorf("%s", got)
	}
	if now, later = atMost("pacman", us, 2); len(now) != 0 || len(later) != 3 {
		t.Error("pacman takes everything or nothing")
	}
	if wire := (model.Selection{Mode: "all", Most: 2}).Wire(); wire.Mode != "all+" {
		t.Errorf("an agent too old for a limit must install nothing: %q", wire.Mode)
	}
}

func TestTheCountdownBeforeARestart(t *testing.T) {
	at := time.Unix(0, 0)
	for _, c := range []struct {
		name    string
		answers []string
		absent  bool
		err     error
		defers  int
		slept   []time.Duration
		words   string
	}{
		{name: "nobody", absent: true},
		{name: "now", answers: []string{answerNow}, words: "at once"},
		{name: "no answer", answers: []string{""}, slept: []time.Duration{5 * time.Minute}, words: "told 5 minutes ahead"},
		{name: "put off", answers: []string{answerLater, answerLater, ""}, defers: 1, slept: []time.Duration{time.Hour, 5 * time.Minute}, words: "off 1 time"},
		{name: "cannot show", answers: []string{""}, err: errors.New("no notify-send"), slept: []time.Duration{5 * time.Minute}, words: "no notify-send"},
	} {
		var slept []time.Duration
		asked := 0
		said, err := countingDown(context.Background(), 5*time.Minute, c.defers,
			func(context.Context, string, time.Duration, bool) (bool, string, error) {
				if c.absent {
					return false, "", nil
				}
				asked++
				return true, c.answers[asked-1], c.err
			},
			func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil },
			func() time.Time { return at })
		if err != nil || !slices.Equal(slept, c.slept) || !strings.Contains(said, c.words) || c.words == "" && said != "" {
			t.Errorf("%s: %q %v %v", c.name, said, slept, err)
		}
	}
}

// scripted answers commands by their first words.
type scripted struct {
	said map[string]string
	ran  []string
}

func (s *scripted) Run(_ context.Context, name string, args ...string) (string, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	s.ran = append(s.ran, line)
	for start, out := range s.said {
		if strings.HasPrefix(line, start) {
			return out, nil
		}
	}
	return "", errors.New("not found")
}

func TestAskingOnALinuxDesktop(t *testing.T) {
	x := &scripted{said: map[string]string{
		"loginctl list-sessions":  "  3 1000 ann seat0 tty2\n  9 0 root - -\n",
		"loginctl show-session 3": "Name=ann\nUser=1000\nType=wayland\nClass=user\nState=active\n",
		"loginctl show-session 9": "Name=root\nUser=0\nType=unspecified\nClass=manager\nState=active\n",
		"runuser -u ann":          "later\n",
	}}
	present, answer, err := askLinux(context.Background(), x, "words", time.Minute, true)
	if !present || answer != answerLater || err != nil {
		t.Errorf("%v %q %v %q", present, answer, err, x.ran)
	}
	x.said = map[string]string{"loginctl list-sessions": ""}
	if present, _, err := askLinux(context.Background(), x, "words", time.Minute, true); present || err != nil {
		t.Errorf("nobody: %v %v", present, err)
	}
}

func TestARestartWaitsForTheCountdown(t *testing.T) {
	var order []string
	h := Host{
		Warn: func(_ context.Context, d time.Duration, defers int) (string, error) {
			order = append(order, "warn "+d.String())
			return "Told.", nil
		},
		Reboot: func(context.Context) (string, error) { order = append(order, "restart"); return "Restarting.", nil },
	}
	state, results := RunTask(context.Background(), model.Task{Warn: 5, Steps: []model.Step{{Kind: "reboot"}}}, model.Caps{}, h)
	if state != "done" || strings.Join(order, ",") != "warn 5m0s,restart" || results[0].Output != "Told. Restarting." {
		t.Errorf("%s %v %+v", state, order, results)
	}
}
