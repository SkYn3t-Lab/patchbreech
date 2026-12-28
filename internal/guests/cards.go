// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package guests

import (
	"context"
	"os"
	"regexp"
	"slices"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

var (
	vmxCard  = regexp.MustCompile(`(?mi)^\s*ethernet\d+\.(?:generatedAddress|address)\s*=\s*"([0-9a-f]{2}(?::[0-9a-f]{2}){5})"`)
	virtCard = regexp.MustCompile(`(?i)\b([0-9a-f]{2}(?::[0-9a-f]{2}){5})\b`)
)

// cardsIn is the addresses of network cards in a text, each once.
func cardsIn(text string, form *regexp.Regexp) []string {
	var all []string
	for _, m := range form.FindAllStringSubmatch(text, -1) {
		if mac := model.SameCard(m[1]); !slices.Contains(all, mac) {
			all = append(all, mac)
		}
	}
	return all
}

// Seen is the guests that run on this machine with their network
// cards, by which a portal knows which of its devices they are. It is
// nothing where they cannot be listed: a restart says why.
func Seen(ctx context.Context, x hostos.Executor, h guestHost) []model.GuestSeen {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	running, err := h.running(ctx)
	if err != nil {
		logs.Logf("debug", "The virtual machines on this machine could not be listed", "error", err.Error())
		return nil
	}
	var all []model.GuestSeen
	for _, g := range running {
		var macs []string
		switch g.Kind {
		case "vmware":
			text, err := os.ReadFile(g.Name)
			if err != nil {
				logs.Logf("debug", "The settings of a virtual machine could not be read", "name", g.short(), "error", err.Error())
			}
			macs = cardsIn(string(text), vmxCard)
		case "libvirt":
			text, err := x.Run(ctx, "virsh", "-c", libvirtSystem, "domiflist", "--domain", g.Name)
			if err != nil {
				logs.Logf("debug", "The network cards of a virtual machine could not be listed", "name", g.short(), "error", err.Error())
			}
			macs = cardsIn(text, virtCard)
		case "virtualbox":
			if b, is := h.(interface {
				cards(context.Context, guest) ([]string, error)
			}); is {
				if macs, err = b.cards(ctx, g); err != nil {
					logs.Logf("debug", "The network cards of a virtual machine could not be listed", "name", g.short(), "error", err.Error())
				}
			}
		}
		if len(macs) > 0 {
			all = append(all, model.GuestSeen{Name: g.short(), MACs: macs})
		}
	}
	return all
}
