// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Commands around an update. A container names its own in labels
// ("lifecycle.pre-update" and its like) and they run inside it. The machine's
// are programs given when this one is started.
const (
	hookLimit = time.Minute // for a command in a container, unless a label says otherwise
	hostLimit = time.Hour   // for a program of the machine
	notNow    = 75          // the exit status that puts an update off: EX_TEMPFAIL of sysexits.h
)

// errPutOff is an update that a command before it asked to have later.
type errPutOff struct{ by string }

func (e *errPutOff) Error() string {
	return e.by + " put the update off (it ended with status 75); it is tried again at the next run"
}

// textLabels gives the labels of an inspected container as text.
func textLabels(config map[string]any) map[string]string {
	out := map[string]string{}
	m, _ := config["Labels"].(map[string]any)
	for k, v := range m {
		out[k], _ = v.(string)
	}
	return out
}

// runHook runs the command a container's label names, inside that container,
// and does nothing when there is none.
func runHook(ctx context.Context, d *Docker, c *Container, which string) error {
	labels := textLabels(c.Config)
	command, _ := label(labels, "lifecycle."+which)
	if command == "" {
		return nil
	}
	name := strings.TrimPrefix(c.Name, "/")
	if !c.State.Running || c.State.Restarting {
		logs.Logf("info", "Not running the "+which+" command of "+name+": the container is not running")
		return nil
	}
	o := ExecOptions{Limit: hookLimit}
	if v, ok := label(labels, "lifecycle."+which+"-timeout"); ok {
		minutes, err := strconv.Atoi(strings.TrimSpace(v))
		switch {
		case err != nil || minutes < 0:
			logs.Logf("warn", "The label lifecycle."+which+"-timeout of "+name+" is not a number of minutes, so its command gets one minute")
		case minutes == 0:
			o.Limit = 365 * 24 * time.Hour // as long as it takes
		default:
			o.Limit = time.Duration(minutes) * time.Minute
		}
	}
	uid, _ := label(labels, "lifecycle.uid")
	gid, _ := label(labels, "lifecycle.gid")
	if o.User = uid; gid != "" {
		if uid == "" {
			logs.Logf("warn", "The label lifecycle.gid of "+name+" is not used without lifecycle.uid")
		} else {
			o.User = uid + ":" + gid
		}
	}
	image, _ := c.Config["Image"].(string)
	signal, _ := c.Config["StopSignal"].(string)
	mine := map[string]string{}
	for k, v := range labels {
		if strings.HasPrefix(k, "patchbreech.") || strings.HasPrefix(k, watchtowerPrefix) {
			mine[k] = v
		}
	}
	about, err := json.Marshal(map[string]any{"name": name, "id": c.ID, "image_name": image, "stop_signal": signal, "labels": mine})
	if err != nil {
		return err
	}
	// The second name is Watchtower's, for a command that was written for it.
	o.Env = []string{"PATCHBREECH_CONTAINER=" + string(about), "WT_CONTAINER=" + string(about)}
	logs.Logf("info", "Running the "+which+" command of "+name)
	res, err := d.Exec(ctx, c.ID, o, "sh", "-c", command)
	if err != nil {
		return err
	}
	said := strings.TrimSpace(res.Stdout + "\n" + res.Stderr)
	return ended(said, res.Exit, "the "+which+" command of "+name)
}

// ended turns how a command ended into what to do about it.
func ended(said string, status int, what string) error {
	said = text.ClipWords(strings.Join(strings.Fields(said), " "), 400)
	switch status {
	case 0:
		if said != "" {
			logs.Logf("info", strings.ToUpper(what[:1])+what[1:]+" said: "+said)
		}
		return nil
	case notNow:
		return &errPutOff{what}
	}
	return &errExit{what, status, said}
}

// before runs what comes before a container is replaced: the machine's
// program and then the container's own command. An error means the container
// is left as it is.
func before(ctx context.Context, d *Docker, c *Container, o Options) error {
	if err := runHost(ctx, o.HostBefore, "before", c); err != nil {
		return refused(err, "program run on this machine before an update")
	}
	if err := runHook(ctx, d, c, "pre-update"); err != nil {
		return refused(err, "pre-update command")
	}
	return nil
}

func refused(err error, what string) error {
	var off *errPutOff
	if errors.As(err, &off) {
		return err
	}
	return fmt.Errorf("its %s failed, so nothing was changed: %w", what, err)
}

// after runs what comes after a container was replaced. The new one is up and
// proved by then, so a failure is said and undoes nothing.
func after(ctx context.Context, d *Docker, id string, o Options) {
	c, err := d.Inspect(ctx, id)
	if err == nil {
		if herr := runHook(ctx, d, c, "post-update"); herr != nil {
			logs.Logf("warn", "After the update of "+strings.TrimPrefix(c.Name, "/")+": "+herr.Error())
		}
		err = runHost(ctx, o.HostAfter, "after", c)
	}
	if err != nil {
		logs.Logf("warn", "After an update: "+err.Error())
	}
}

// checkHook runs a container's command around a check, whose failure changes
// nothing.
func checkHook(ctx context.Context, d *Docker, s Summary, which string) {
	if v, _ := label(s.Labels, "lifecycle."+which); v == "" || ctx.Err() != nil {
		return
	}
	c, err := d.Inspect(ctx, s.ID)
	if err == nil {
		err = runHook(ctx, d, c, which)
	}
	if err != nil {
		logs.Logf("warn", "The "+which+" command of "+nameOf(s)+": "+err.Error())
	}
}

// runHost runs a program of this machine, with the container's name and image
// in its environment and nothing of either in a shell.
func runHost(ctx context.Context, program, when string, c *Container) error {
	if program == "" {
		return nil
	}
	limited, cancel := context.WithTimeout(ctx, hostLimit)
	defer cancel()
	image, _ := c.Config["Image"].(string)
	cmd := exec.CommandContext(limited, program)
	cmd.Env = append(os.Environ(), "PATCHBREECH_WHEN="+when, "PATCHBREECH_NAME="+strings.TrimPrefix(c.Name, "/"), "PATCHBREECH_ID="+c.ID, "PATCHBREECH_IMAGE="+image)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.WaitDelay = 5 * time.Second
	logs.Logf("info", "Running "+program+" "+when+" the update of "+strings.TrimPrefix(c.Name, "/"))
	err := cmd.Run()
	var status *exec.ExitError
	switch {
	case limited.Err() != nil && ctx.Err() == nil:
		return fmt.Errorf("%s did not finish within %s and was stopped", program, hostLimit)
	case errors.As(err, &status) && status.ExitCode() > 0:
		return ended(out.String(), status.ExitCode(), program)
	case err != nil:
		return err
	}
	return ended(out.String(), 0, program)
}
