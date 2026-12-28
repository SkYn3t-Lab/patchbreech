// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Firmware and drivers of Lenovo machines on Windows, through Lenovo's own
// PowerShell module, Lenovo.Client.Update, where it is installed for all
// users. The module checks Lenovo's signature on whatever it installs. Its
// words are those of Lenovo's guide and of version 1.0.7. It was written
// without a machine made by Lenovo to install anything on.
//
// As with all firmware, a job or a policy has to name this kind. The module
// is told which updates to install, so nothing else is installed.

type lenovoProvider struct {
	x hostos.Executor
	// module is the module's folder, or nothing.
	module func() string
}

func (lenovoProvider) Name() string { return model.LenovoKind }

// lenovoModule looks where a module is installed for all users and nowhere
// else: only an administrator can put one there.
func lenovoModule() string {
	at := filepath.Join(os.Getenv("ProgramFiles"), "WindowsPowerShell", "Modules", "Lenovo.Client.Update")
	if _, err := os.Stat(at); os.Getenv("ProgramFiles") == "" || err != nil {
		return ""
	}
	return at
}

func (p lenovoProvider) Present(context.Context) bool { return p.module() != "" }

// lenovoScript lists the updates this machine needs, one to a line, and with
// -Install installs those named and says how each went. The machine's model
// is found by the module; -Model lists all there is for another.
const lenovoScript = `param([string]$Module, [string]$Work, [string]$Install = '', [string]$Model = '')
$ErrorActionPreference = 'Continue'
$ProgressPreference = 'SilentlyContinue'
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding $false
Import-Module $Module -ErrorAction Stop
$ask = @{ ScratchDirectory = $Work; ErrorVariable = 'skipped'; ErrorAction = 'SilentlyContinue' }
if ($Model) { $ask.Model = $Model; $ask.All = $true }
$needed = @(Get-LnvUpdate @ask 3>$null)
if (-not $Install) {
    foreach ($u in $needed) {
        'update ' + (ConvertTo-Json -Compress @{ id = "$($u.ID)"; title = "$($u.Title)"; version = "$($u.Version)"; severity = "$($u.Severity)"; restart = [int]$u.RebootType; alone = [bool]$u.Installer.Unattended; command = "$($u.Installer.Command)" })
    }
    foreach ($e in $skipped) { 'skipped ' + ("$e" -replace '\s+', ' ') }
    "listed $($needed.Count)"
    exit 0
}
foreach ($id in $Install.Split(',')) {
    $why = ''
    $one = @($needed | Where-Object { $_.ID -eq $id })
    if ($one.Count -eq 0) { 'result ' + (ConvertTo-Json -Compress @{ id = $id; why = 'Lenovo no longer offers it to this machine' }); continue }
    $did = @($one[0] | Install-LnvUpdate -Path $Work -ErrorVariable why -ErrorAction SilentlyContinue 3>$null)[-1]
    $reason = "$($did.FailureReason)"
    if (-not $reason) { $reason = "$(@($why)[0])" }
    'result ' + (ConvertTo-Json -Compress @{ id = $id; ok = [bool]$did.Success; status = "$($did.ExitCode)"; pending = "$($did.PendingAction)"; why = $reason })
}
`

type lenovoUpdate struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Version  string `json:"version"`
	Severity string `json:"severity"`
	Restart  int    `json:"restart"` // Lenovo's reboot type
	Alone    bool   `json:"alone"`
	Command  string `json:"command"`
	u        model.Update
}

var (
	lenovoID     = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,60}$`)
	lenovoListed = regexp.MustCompile(`(?m)^listed (\d+)\s*$`)
	// lenovoBIOS is the installers of a BIOS that the module starts in words
	// of its own, which keep them from restarting the machine.
	lenovoBIOS = regexp.MustCompile(`(?i)winuptp\.exe|Flash\.cmd`)
)

// parseLenovo reads what the script listed, and refuses a list that does not
// hold as many as the script says it does.
func parseLenovo(out string) ([]lenovoUpdate, error) {
	said := lenovoListed.FindStringSubmatch(out)
	if said == nil {
		return nil, errors.New("Lenovo's update module did not say how many updates there are")
	}
	var list []lenovoUpdate
	lost := ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if left, is := strings.CutPrefix(line, "skipped "); is {
			// How PowerShell itself ends a pipeline early, which it also
			// puts among the errors.
			if strings.Contains(left, "StopUpstreamCommandsException") {
				continue
			}
			lost = left
			logs.Logf("warn", "Lenovo's update module left something out", "why", text.ClipWords(left, 300))
			continue
		}
		body, is := strings.CutPrefix(line, "update ")
		if !is {
			continue
		}
		var l lenovoUpdate
		if err := json.Unmarshal([]byte(body), &l); err != nil || !lenovoID.MatchString(l.ID) {
			return nil, errors.New("Lenovo's update module listed an update that could not be read")
		}
		l.u = model.Update{Provider: model.LenovoKind, Name: strings.TrimSpace(l.Title), Target: l.Version}
		if l.u.Name == "" {
			l.u.Name = l.ID
		}
		// The module's word for a version it cannot read.
		if l.Version == "" || l.Version == "0.0.0.0" {
			l.u.Target = l.ID
		}
		l.u.Severity = map[string]string{"critical": "critical", "recommended": "moderate", "optional": "low"}[strings.ToLower(l.Severity)]
		list = append(list, l)
	}
	if fmt.Sprint(len(list)) != said[1] {
		return nil, fmt.Errorf("Lenovo's update module says there are %s updates, and %d of them could be read", said[1], len(list))
	}
	// Lenovo has no list for this model, or it could not be fetched.
	if len(list) == 0 && lost != "" {
		return nil, errors.New("Lenovo's update module found nothing and reported: " + text.ClipWords(lost, 300))
	}
	return list, nil
}

func (p lenovoProvider) pending(ctx context.Context, work string) ([]lenovoUpdate, error) {
	out, err := hostos.Powershell(ctx, p.x, lenovoScript, "-Module", p.module(), "-Work", work)
	if err != nil {
		return nil, fmt.Errorf("Lenovo's update module: %w", err)
	}
	return parseLenovo(out)
}

func lenovoMark(u model.Update) string { return model.LenovoKind + "\x00" + u.Name + "\x00" + u.Target }

func (p lenovoProvider) Scan(ctx context.Context) ([]model.Update, error) {
	work, err := hostos.PrivateFolder()
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	list, err := p.pending(ctx, work)
	if err != nil {
		return nil, err
	}
	firmwareWritten.Lock()
	defer firmwareWritten.Unlock()
	var out []model.Update
	for _, l := range list {
		if firmwareWritten.of[lenovoMark(l.u)] {
			l.u.Restart = "pending"
		}
		out = append(out, l.u)
	}
	return out, nil
}

// restartsAlone says whether an installer restarts the machine or turns it off
// by itself, which are Lenovo's reboot types 1, 4 and 5.
func (l lenovoUpdate) restartsAlone() bool {
	return (l.Restart == 1 || l.Restart == 4 || l.Restart == 5) && !lenovoBIOS.MatchString(l.Command)
}

// lenovoOrder says which updates are started, and why each other one is not.
// One whose installer restarts the machine is started only by a job that
// restarts it anyway, as the last, and never two of them.
func lenovoOrder(list []lenovoUpdate, restart bool) (start []lenovoUpdate, not []string) {
	var last []lenovoUpdate
	for _, l := range list {
		switch {
		case !l.Alone:
			not = append(not, l.u.Name+": Lenovo says that its installer needs somebody at the machine, so it was not started")
		case !l.restartsAlone():
			start = append(start, l)
		case !restart:
			not = append(not, l.u.Name+": its installer restarts the machine by itself, so it is started only by a job that may restart the machine")
		case l.Restart == 4:
			not = append(not, l.u.Name+": its installer turns the machine off, and nothing here could turn it on again, so it was not started")
		case len(last) > 0:
			not = append(not, l.u.Name+": it waits for the next job, because "+last[0].u.Name+" restarts the machine first")
		default:
			last = append(last, l)
		}
	}
	return append(start, last...), not
}

func (p lenovoProvider) Apply(ctx context.Context, updates []model.Update) error {
	work, err := hostos.PrivateFolder()
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	list, err := p.pending(ctx, work)
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(l lenovoUpdate) bool {
		return !slices.ContainsFunc(updates, func(u model.Update) bool { return lenovoMark(u) == lenovoMark(l.u) })
	})
	start, failed := lenovoOrder(list, mayRestart(ctx))
	var ids []string
	chosen := map[string]lenovoUpdate{}
	for _, l := range start {
		chosen[l.ID], ids = l, append(ids, l.ID)
	}
	if len(ids) > 0 {
		out, err := hostos.Powershell(Joined(ctx), p.x, lenovoScript, "-Module", p.module(), "-Work", work, "-Install", strings.Join(ids, ","))
		if err != nil {
			return fmt.Errorf("Lenovo's update module: %w", err)
		}
		for _, line := range strings.Split(out, "\n") {
			body, is := strings.CutPrefix(strings.TrimSpace(line), "result ")
			var r struct {
				ID, Status, Pending, Why string
				OK                       bool
			}
			if !is || json.Unmarshal([]byte(body), &r) != nil {
				continue
			}
			l, asked := chosen[r.ID]
			if !asked {
				continue
			}
			delete(chosen, r.ID)
			if !r.OK {
				failed = append(failed, strings.TrimSuffix(l.u.Name+": "+r.Why+" (status "+r.Status+")", " (status )"))
			} else if r.Pending != "" && r.Pending != "NONE" {
				firmwareWritten.Lock()
				firmwareWritten.of[lenovoMark(l.u)] = true
				firmwareWritten.Unlock()
			}
		}
		for _, id := range ids {
			if l, silent := chosen[id]; silent {
				failed = append(failed, l.u.Name+": Lenovo's update module did not say how it went")
			}
		}
	}
	if len(failed) > 0 {
		return errors.New(strings.Join(failed, "; "))
	}
	return nil
}
