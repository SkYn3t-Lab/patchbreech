// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package model

import (
	"strings"
)

// SameCard is the address of a network card in one way of writing it.
func SameCard(mac string) string { return strings.ToLower(strings.ReplaceAll(mac, "-", ":")) }
