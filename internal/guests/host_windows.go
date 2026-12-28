// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package guests

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

const guestsSettle = guestsQuiet

var getTickCount64 = syscall.NewLazyDLL(updates.System32("kernel32.dll")).NewProc("GetTickCount64")

func startedAt() time.Time {
	ms, _, _ := getTickCount64.Call()
	return time.Now().Add(-time.Duration(ms) * time.Millisecond)
}

// installing reports whether the Windows Modules Installer runs, which it
// does only while an update is being worked on.
func installing(ctx context.Context) bool {
	out, err := exec.CommandContext(ctx, "sc.exe", "query", "TrustedInstaller").Output()
	return err == nil && !strings.Contains(string(out), " 1  ")
}

func restartNow(ctx context.Context) error {
	return exec.CommandContext(ctx, "shutdown", "/r", "/t", "5").Run()
}

func Local() guestHost { return windowsGuests{hostos.Local{}, boxManageAs} }

// boxManageAs runs VBoxManage as somebody with an account here, signed in or
// not. VirtualBox's own service has all of one person's programs talk to
// the same VirtualBox, whichever session they are in.
func boxManageAs(ctx context.Context, owner string, args ...string) (string, error) {
	program := filepath.Join(os.Getenv("ProgramFiles"), "Oracle", "VirtualBox", "VBoxManage.exe")
	if _, err := os.Stat(program); err != nil {
		return "", errors.New("VBoxManage.exe, which comes with VirtualBox, is not where its installer puts it")
	}
	people, err := updates.Everybody()
	if err != nil {
		return "", err
	}
	for _, who := range people {
		if strings.EqualFold(who.Name, owner) {
			who.AtDesk = true
			out, err := updates.AsPerson{Who: who}.Run(ctx, program, args...)
			if said := strings.TrimSpace(out); err != nil && said != "" {
				err = fmt.Errorf("%w: %s", err, said)
			}
			return out, err
		}
	}
	return "", fmt.Errorf("%s, whose virtual machine it is, has no profile here", owner)
}

// windowsGuests is VMware Workstation and VirtualBox. VMware's own list of what runs is the
// account's that asks and is empty for the system account, so the guests are
// read from their processes. Hyper-V's are not among them: Windows shuts
// those down, or saves them, as each is set to.
type windowsGuests struct {
	x hostos.Executor
	boxManage
}

const guestsScript = `param([string]$Do, [string]$Vmx, [string]$Was)
$ErrorActionPreference = 'Stop'
$tab = [char]9
$auto = 'VmwareAutostartService'
function vmrun {
    foreach ($root in ${env:ProgramFiles(x86)}, $env:ProgramFiles) {
        $at = Join-Path $root 'VMware\VMware Workstation\vmrun.exe'
        if (Test-Path -LiteralPath $at) { return $at }
    }
    throw 'vmrun.exe, which comes with VMware Workstation, is not where its installer puts it'
}
switch ($Do) {
    'list' {
        foreach ($p in Get-CimInstance Win32_Process -Filter "Name='vmware-vmx.exe' OR Name='VBoxHeadless.exe' OR Name='VirtualBoxVM.exe'") {
            if ($p.Name -ne 'vmware-vmx.exe') {
                # Which guest it is it tells nobody, not the system account
                # either. Whose it is, Windows says.
                $o = Invoke-CimMethod -InputObject $p -MethodName GetOwner
                if ($o.User) { "boxes$tab$($o.Domain)\$($o.User)" } else { "unknown$tab$($p.Name)" }
                continue
            }
            $m = [regex]::Match("$($p.CommandLine)", '"?([A-Za-z]:\\[^"]*?\.vmx)"?')
            if (-not $m.Success) { "unknown$tab$($p.Name)"; continue }
            $vmx = $m.Groups[1].Value
            # The process of a guest that has shut down can stay behind. The
            # guest's own log says that it ended.
            $log = Join-Path (Split-Path -Parent $vmx) 'vmware.log'
            $tail = @(Get-Content -LiteralPath $log -Tail 8 -ErrorAction SilentlyContinue)
            if (@($tail | Where-Object { $_ -match 'VMX exit \(0\)' }).Count) { continue }
            "vmware$tab$vmx"
        }
        'done'
    }
    'stop' {
        # Shutting down takes minutes, and vmrun waits for it: left to run.
        Start-Process -FilePath (vmrun) -ArgumentList ('-T ws stop "' + $Vmx + '" soft') -WindowStyle Hidden
    }
    'start' {
        $out = & (vmrun) -T ws start $Vmx nogui 2>&1
        if ($LASTEXITCODE -ne 0) { throw "$out" }
    }
    'hold' {
        $s = Get-CimInstance Win32_Service -Filter "Name='$auto'"
        if ($s) { "was$tab$($s.StartMode)"; Set-Service -Name $auto -StartupType Manual }
    }
    'release' {
        if ($Was -eq 'Auto') { Set-Service -Name $auto -StartupType Automatic }
        # Starting it starts the guests on its list, the way they are
        # started with the machine.
        if ($Was -eq 'Auto') { Restart-Service -Name $auto -Force; Start-Sleep -Seconds 20 }
    }
}
`

func (w windowsGuests) run(ctx context.Context, args ...string) (string, error) {
	return hostos.Powershell(ctx, w.x, guestsScript, args...)
}

func (w windowsGuests) running(ctx context.Context) ([]guest, error) {
	out, err := w.run(ctx, "-Do", "list")
	if err != nil {
		return nil, err
	}
	all, err := parseGuests(out)
	if err != nil {
		return nil, err
	}
	return w.boxManage.named(ctx, all)
}

func (w windowsGuests) stop(ctx context.Context, g guest) error {
	if g.Kind == "virtualbox" {
		return w.boxManage.stop(ctx, g)
	}
	_, err := w.run(ctx, "-Do", "stop", "-Vmx", g.Name)
	return err
}

func (w windowsGuests) start(ctx context.Context, g guest) error {
	if g.Kind == "virtualbox" {
		return w.boxManage.start(ctx, g)
	}
	_, err := w.run(ctx, "-Do", "start", "-Vmx", g.Name)
	return err
}

func (w windowsGuests) hold(ctx context.Context) (string, error) {
	out, err := w.run(ctx, "-Do", "hold")
	_, was, _ := strings.Cut(strings.TrimSpace(out), "\t")
	return was, err
}

func (w windowsGuests) release(ctx context.Context, was string) error {
	if was == "" {
		return nil
	}
	_, err := w.run(ctx, "-Do", "release", "-Was", was)
	return err
}
