// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	_ "embed"
	"slices"
	"strings"
)

// Definitions that are ready to use, for programs people often put on a
// machine by hand. Each was held against what its maker publishes, by
// TestLiveReadyPrograms, which fetches, checks and runs every one. A
// definition is only where a form starts: the path is where the maker's own
// instructions put the program, and what restarts a service is for whoever
// knows the machine to say.

// awsKey is the key in the installation guide of the AWS CLI, which gives
// its fingerprint as FB5D B77F D5C1 18B8 0511 ADA8 A631 0ACC 4672 475C.
//
//go:embed keys/aws-cli.asc
var awsKey string

// readyProgram is a definition with the machines it is for.
type readyProgram struct {
	VendorProgram
	// On is empty for Linux on both amd64 and arm64.
	On string
}

func (r readyProgram) For() string {
	if r.On == "" {
		return "Linux on amd64 and arm64"
	}
	return r.On
}

const onAMD64 = "Linux on amd64"

// readyPrograms is in the order of their names.
var readyPrograms = func() []readyProgram {
	bin := func(name string) string { return "/usr/local/bin/" + name }
	all := []readyProgram{
		{VendorProgram{Name: "age", Path: bin("age"), VersionArgs: []string{"--version"}, Repo: "FiloSottile/age",
			File: "age-v{version}-linux-{arch}.tar.gz", Member: "age/age", Sum: sumOfGitHub}, ""},
		{VendorProgram{Name: "AWS CLI", Path: bin("aws"), VersionArgs: []string{"--version"},
			VersionURL: "https://raw.githubusercontent.com/aws/aws-cli/v2/CHANGELOG.rst",
			File:       "https://awscli.amazonaws.com/awscli-exe-linux-{machine}-{version}.zip", Member: "aws/install",
			Sig: "https://awscli.amazonaws.com/awscli-exe-linux-{machine}-{version}.zip.sig", Key: awsKey,
			Installer: true, InstallArgs: []string{"--update"}}, ""},
		{VendorProgram{Name: "Bitwarden CLI", Path: bin("bw"), VersionArgs: []string{"--version"}, Repo: "bitwarden/clients", Tags: "cli-v",
			File: "bw-bit-linux-{version}.zip", Member: "bw", Sum: sumOfGitHub}, onAMD64},
		{VendorProgram{Name: "cloudflared", Path: bin("cloudflared"), VersionArgs: []string{"--version"}, Repo: "cloudflare/cloudflared",
			File: "cloudflared-linux-{arch}", Sum: sumOfGitHub}, ""},
		{VendorProgram{Name: "GitHub CLI", Path: bin("gh"), VersionArgs: []string{"--version"}, Repo: "cli/cli",
			File: "gh_{version}_linux_{arch}.tar.gz", Member: "gh_{version}_linux_{arch}/bin/gh", Sum: "gh_{version}_checksums.txt"}, ""},
		{VendorProgram{Name: "gitleaks", Path: bin("gitleaks"), VersionArgs: []string{"version"}, Repo: "gitleaks/gitleaks",
			File: "gitleaks_{version}_linux_x64.tar.gz", Member: "gitleaks", Sum: "gitleaks_{version}_checksums.txt"}, onAMD64},
		{VendorProgram{Name: "helm", Path: bin("helm"), VersionArgs: []string{"version", "--short"}, VersionURL: "https://get.helm.sh/helm-latest-version",
			File: "https://get.helm.sh/helm-v{version}-linux-{arch}.tar.gz", Member: "linux-{arch}/helm",
			Sum: "https://get.helm.sh/helm-v{version}-linux-{arch}.tar.gz.sha256sum"}, ""},
		{VendorProgram{Name: "k3s", Path: bin("k3s"), VersionArgs: []string{"--version"}, Repo: "k3s-io/k3s",
			File: "k3s", Sum: "sha256sum-amd64.txt"}, onAMD64},
		{VendorProgram{Name: "k9s", Path: bin("k9s"), VersionArgs: []string{"version", "--short"}, Repo: "derailed/k9s",
			File: "k9s_Linux_{arch}.tar.gz", Member: "k9s", Sum: "checksums.sha256"}, ""},
		{VendorProgram{Name: "kubectl", Path: bin("kubectl"), VersionArgs: []string{"version", "--client"}, VersionURL: "https://dl.k8s.io/release/stable.txt",
			File: "https://dl.k8s.io/release/v{version}/bin/linux/{arch}/kubectl", Sum: "https://dl.k8s.io/release/v{version}/bin/linux/{arch}/kubectl.sha256"}, ""},
		{VendorProgram{Name: "node_exporter", Path: bin("node_exporter"), VersionArgs: []string{"--version"}, Repo: "prometheus/node_exporter",
			File: "node_exporter-{version}.linux-{arch}.tar.gz", Member: "node_exporter-{version}.linux-{arch}/node_exporter", Sum: "sha256sums.txt"}, ""},
		{VendorProgram{Name: "rclone", Path: bin("rclone"), VersionArgs: []string{"version"}, Repo: "rclone/rclone",
			File: "rclone-v{version}-linux-{arch}.zip", Member: "rclone-v{version}-linux-{arch}/rclone", Sum: "SHA256SUMS"}, ""},
		{VendorProgram{Name: "restic", Path: bin("restic"), VersionArgs: []string{"version"}, Repo: "restic/restic",
			File: "restic_{version}_linux_{arch}.bz2", Sum: "SHA256SUMS"}, ""},
		{VendorProgram{Name: "runc", Path: "/usr/local/sbin/runc", VersionArgs: []string{"--version"}, Repo: "opencontainers/runc",
			File: "runc.{arch}", Sum: "runc.sha256sum"}, ""},
		{VendorProgram{Name: "sops", Path: bin("sops"), VersionArgs: []string{"--version", "--disable-version-check"}, Repo: "getsops/sops",
			File: "sops-v{version}.linux.{arch}", Sum: "sops-v{version}.checksums.txt"}, ""},
		{VendorProgram{Name: "Trivy", Path: bin("trivy"), VersionArgs: []string{"--version"}, Repo: "aquasecurity/trivy",
			File: "trivy_{version}_Linux-64bit.tar.gz", Member: "trivy", Sum: "trivy_{version}_checksums.txt"}, onAMD64},
		{VendorProgram{Name: "Velociraptor", Path: bin("velociraptor"), VersionArgs: []string{"version"}, Repo: "Velocidex/velociraptor",
			File: "velociraptor-v{version}-linux-{arch}.gz", Sum: sumOfGitHub}, ""},
		{VendorProgram{Name: "yq", Path: bin("yq"), VersionArgs: []string{"--version"}, Repo: "mikefarah/yq",
			File: "yq_linux_{arch}", Sum: sumOfGitHub}, ""},
	}
	slices.SortFunc(all, func(a, b readyProgram) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return all
}()

// readyNamed is the definition of that name, or an empty one.
func readyNamed(name string) VendorProgram {
	for _, r := range readyPrograms {
		if r.Name == name {
			return r.VendorProgram
		}
	}
	return VendorProgram{}
}
