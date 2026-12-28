// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"runtime"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

const signerScript = `param([string]$Path)
$ErrorActionPreference = 'Stop'
$s = Get-AuthenticodeSignature -LiteralPath $Path
"$($s.Status)"
if ($s.SignerCertificate) { $s.SignerCertificate.GetNameInfo('SimpleName', $false) }
`

// signedBy reports, as nothing, that Windows finds a file's signature good
// and the certificate it was made with is for that name.
func signedBy(ctx context.Context, x hostos.Executor, file, signer string) error {
	if runtime.GOOS != "windows" {
		return errors.New("a signer can be checked on Windows only, so nothing was installed: give the file with the published sum")
	}
	out, err := hostos.Powershell(ctx, x, signerScript, "-Path", file)
	if err != nil {
		return err
	}
	return signerSays(out, signer)
}

func signerSays(out, signer string) error {
	state, name, _ := strings.Cut(strings.TrimSpace(strings.ReplaceAll(out, "\r", "")), "\n")
	name = strings.TrimSpace(name)
	switch {
	case strings.TrimSpace(state) != "Valid":
		return errors.New("Windows does not find the file's signature good (" + strings.TrimSpace(state) + "), so nothing was installed")
	case !strings.EqualFold(name, signer):
		return errors.New("the file is signed by " + name + " and not by " + signer + ", so nothing was installed")
	}
	return nil
}
