// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// putOff is how long one "later" puts a restart off.
const putOff = time.Hour

// What the person answered. Anything else is no answer.
const (
	answerNow   = "now"
	answerLater = "later"
)

// asking shows the people signed in a message and waits at most this long
// for an answer. present is false when nobody is signed in.
type asking func(ctx context.Context, words string, wait time.Duration, mayPutOff bool) (present bool, answer string, err error)

// Countdown tells a person signed in that the machine is about to restart,
// lets them put it off as often as the job allows, and returns when the
// restart may be made. With nobody signed in nothing waits. An error means
// the agent was stopped while waiting, and no restart is to be made.
func Countdown(ctx context.Context, countdown time.Duration, defers int) (string, error) {
	return countingDown(ctx, countdown, defers, askSignedIn, sleepBeating, time.Now)
}

func countingDown(ctx context.Context, countdown time.Duration, defers int, ask asking, sleep func(context.Context, time.Duration) error, clock func() time.Time) (string, error) {
	minutes := int(countdown / time.Minute)
	for put := 0; ; {
		mayPutOff := put < defers
		words := fmt.Sprintf("This computer restarts in %s to finish installing updates. Save your work.", text.Plural(minutes, "minute"))
		if mayPutOff {
			words += fmt.Sprintf(" You can put it off by an hour, %d more time(s).", defers-put)
		}
		began := clock()
		present, answer, err := ask(ctx, words, countdown, mayPutOff)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		switch {
		case err != nil && !present:
			return "Whether anybody is signed in could not be read, so nothing waited: " + err.Error(), nil
		case !present:
			return "", nil
		case err == nil && answer == answerNow:
			return "The person signed in chose to restart at once.", nil
		case err == nil && answer == answerLater && mayPutOff:
			put++
			if err := sleep(ctx, putOff); err != nil {
				return "", err
			}
			continue
		}
		if err := sleep(ctx, countdown-clock().Sub(began)); err != nil {
			return "", err
		}
		said := fmt.Sprintf("The person signed in was told %s ahead", text.Plural(minutes, "minute"))
		if err != nil {
			said = "The person signed in could not be shown a message with buttons (" + err.Error() + "), and the restart waited " + text.Plural(minutes, "minute")
		}
		if put > 0 {
			said += fmt.Sprintf(", and put the restart off %s", text.Plural(put, "time"))
		}
		return said + ".", nil
	}
}

// sleepBeating waits, showing the health check that the agent is alive.
func sleepBeating(ctx context.Context, d time.Duration) error {
	until := time.Now().Add(d)
	for {
		left := time.Until(until)
		if left <= 0 {
			return nil
		}
		hostos.Beat("running", time.Now())
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(left, time.Minute)):
		}
	}
}

// login is one login session as systemd's loginctl shows it.
type login struct {
	Name, User, Type, Class, State string
}

// loginOf reads what "loginctl show-session ID -p Name -p User -p Type
// -p Class -p State" prints, one Key=value to a line (loginctl(1)).
func loginOf(out string) login {
	var s login
	for _, line := range strings.Split(out, "\n") {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch key {
		case "Name":
			s.Name = value
		case "User":
			s.User = value
		case "Type":
			s.Type = value
		case "Class":
			s.Class = value
		case "State":
			s.State = value
		}
	}
	return s
}

// person says whether a session is somebody at work, not a service's or one
// that is closing, and graphical whether it has a desktop to show a
// notification on.
func (s login) person() bool {
	return s.Class == "user" && s.State != "closing" && s.Name != "" && !strings.HasPrefix(s.Name, "-") && s.User != "" && strings.Trim(s.User, "0123456789") == ""
}

func (s login) graphical() bool { return s.Type == "x11" || s.Type == "wayland" }

var errNoDesktop = errors.New("they are signed in without a desktop, and were told in their terminals")

// askLinux asks through the desktop's notifications where there is a
// desktop (notify-send(1) --action, which waits for the choice), and tells
// everybody at a terminal with wall(1), which can take no answer.
func askLinux(ctx context.Context, x hostos.Executor, words string, wait time.Duration, mayPutOff bool) (bool, string, error) {
	list, err := x.Run(ctx, "loginctl", "list-sessions", "--no-legend")
	if err != nil {
		return false, "", fmt.Errorf("loginctl did not list who is signed in: %w", err)
	}
	var people []login
	for _, line := range strings.Split(list, "\n") {
		id := strings.Fields(line)
		if len(id) == 0 || strings.HasPrefix(id[0], "-") {
			continue
		}
		out, err := x.Run(ctx, "loginctl", "show-session", id[0], "-p", "Name", "-p", "User", "-p", "Type", "-p", "Class", "-p", "State")
		if err != nil {
			continue // it ended in between
		}
		if s := loginOf(out); s.person() {
			people = append(people, s)
		}
	}
	if len(people) == 0 {
		return false, "", nil
	}
	for _, s := range people {
		if !s.graphical() {
			continue
		}
		args := []string{"-u", s.Name, "--", "env", "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/" + s.User + "/bus",
			"notify-send", "--urgency=critical", "--app-name=patchbreech", "--action=" + answerNow + "=Restart now"}
		if mayPutOff {
			args = append(args, "--action="+answerLater+"=Later")
		}
		limited, stop := context.WithTimeout(ctx, wait)
		out, err := x.Run(limited, "runuser", append(args, "Restart required", words)...)
		timedOut := limited.Err() != nil && ctx.Err() == nil
		stop()
		if timedOut {
			return true, "", nil
		}
		if err != nil {
			x.Run(ctx, "wall", words)
			return true, "", fmt.Errorf("notify-send could not show the message: %w", err)
		}
		return true, strings.TrimSpace(out), nil
	}
	if _, err := x.Run(ctx, "wall", words); err != nil {
		return true, "", fmt.Errorf("wall could not tell them: %w", err)
	}
	return true, "", errNoDesktop
}
