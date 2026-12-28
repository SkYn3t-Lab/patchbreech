// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package guests

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// xcpGuests is the virtual machines of an XCP-ng host, which are asked to
// shut down with xe before the host restarts (XCP-ng documentation,
// "Updates": move or shut down the machines, then restart).
type xcpGuests struct{ x hostos.Executor }

var xcpID = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// The host's own identifier, so that a member of a pool stops only the
// machines that run on it.
const xcpHost = `. /etc/xensource-inventory && echo "$INSTALLATION_UUID"`

func (h xcpGuests) running(ctx context.Context) ([]guest, error) {
	host, err := h.x.Run(ctx, "sh", "-c", xcpHost)
	host = strings.TrimSpace(host)
	if err != nil || !xcpID.MatchString(host) {
		return nil, errors.New("this XCP-ng host's identifier could not be read from /etc/xensource-inventory, so its virtual machines are not known")
	}
	out, err := h.x.Run(ctx, "xe", "vm-list", "resident-on="+host, "power-state=running", "is-control-domain=false", "--minimal")
	if err != nil {
		return nil, err
	}
	var all []guest
	for _, id := range strings.Split(strings.TrimSpace(out), ",") {
		if id == "" {
			continue
		}
		if !xcpID.MatchString(id) {
			return nil, errors.New("xe's list of virtual machines could not be read")
		}
		// The name is for people; the machine is always addressed by its ID.
		label, err := h.x.Run(ctx, "xe", "vm-param-get", "uuid="+id, "param-name=name-label")
		if label = text.Clip(strings.TrimSpace(label), 255); err != nil || label == "" {
			label = id
		}
		all = append(all, guest{Kind: "xcp-ng", Name: label, ID: id})
	}
	return all, nil
}

func (h xcpGuests) stop(ctx context.Context, g guest) error {
	_, err := h.x.Run(ctx, "xe", "vm-shutdown", "uuid="+g.ID)
	return err
}

func (h xcpGuests) start(ctx context.Context, g guest) error {
	_, err := h.x.Run(ctx, "xe", "vm-start", "uuid="+g.ID)
	return err
}

// hold has nothing to do: the machines are started again one by one.
func (xcpGuests) hold(context.Context) (string, error)  { return "", nil }
func (xcpGuests) release(context.Context, string) error { return nil }
