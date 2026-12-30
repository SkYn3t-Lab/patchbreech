// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// Program is one patch of the quilt: an installed program with the updates
// that wait for it, or a group of small parts nobody thinks of one by one.
type Program struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Maker   string `json:"maker"`
	Version string `json:"version"`
	// Kind is "system", "driver", "network", "local", "store", "group" or
	// "unknown", and Area how much of the computer it reaches: 8, 4, 2 or 1.
	Kind     string   `json:"kind"`
	Area     int      `json:"area"`
	Updates  []string `json:"updates"` // their keys
	Parts    []string `json:"parts"`   // of a group
	NoSource bool     `json:"no_source"`
	// Source is the page somebody gave for a program that has no source of
	// its own, and Sourceable a program that one can be given for.
	Source     string `json:"source"`
	Sourceable bool   `json:"sourceable"`
	Way        string `json:"way"` // how it is updated, or nothing when that is not for one to choose
	// Removable is a program that can be uninstalled from here: not the
	// system, a driver, a group of parts or what this program's own window
	// is drawn with.
	Removable bool `json:"removable"`
	removal   updates.Removal
	// titles are what the parts of a group are called, by their updates' keys.
	titles map[string]string
}

// What the kinds mean for the size of a patch.
const (
	system  = "system"
	driver  = "driver"
	network = "network"
	local   = "local"
	store   = "store"
	group   = "group"
	unknown = "unknown"
)

// Programs that open what comes from the internet. A browser opens
// everything, all day.
var (
	browsers = regexp.MustCompile(`(?i)\b(firefox|chrome|chromium|edge|brave|opera|vivaldi|safari|tor browser)\b`)
	// WebView2 is the engine of a browser, and a part of other programs.
	engine  = regexp.MustCompile(`(?i)webview`)
	online  = regexp.MustCompile(`(?i)\b(thunderbird|outlook|teams|zoom|slack|discord|signal|telegram|whatsapp|skype|spotify|steam|epic games|battle\.net|office|word|excel|powerpoint|onedrive|dropbox|vlc|7-zip|winrar|adobe|acrobat|reader|java|openssh|openssl|putty|winscp|filezilla|curl|wget|nginx|apache2|httpd|samba|openvpn|wireguard|docker|podman|vmware|virtualbox|qbittorrent|transmission|copilot|postgresql|mysql|mariadb|sudo)\b`)
	drivers = regexp.MustCompile(`(?i)(\bdrivers?\b|\bchipset\b|\bfirmware\b|\bbios\b|^nvidia |^realtek |^amd software|^intel\(r\) |^synaptics|^logi |^logitech )`)
)

// Small parts that other programs bring along, and the group they are in.
var groups = []struct {
	name string
	is   *regexp.Regexp
}{
	{"Visual C++ runtimes", regexp.MustCompile(`(?i)visual c\+\+ .*(redistributable|runtime)|^microsoft\.vcredist\.`)},
	{".NET runtimes", regexp.MustCompile(`(?i)^microsoft (windows desktop runtime|\.net |asp\.net)|^microsoft\.dotnet\.`)},
	{"Windows components", regexp.MustCompile(`(?i)webview2|windows app ?runtime|application compatibility|app installer|windows software development kit|windows sdk|^microsoft update health|language pack`)},
}

// ofSystem are the kinds of update that are the system's own.
var ofSystem = map[string]bool{"windows-update": true, model.WindowsOptionalKind: true, "softwareupdate": true, "freebsd-update": true, "openwrt": true, "apt": true, "dnf": true, "yum": true, "zypper": true, "pacman": true, "apk": true, "opkg": true, "pkg": true, "syspatch": true, "openbsd-release": true, "openbsd-pkg": true, "pkgin": true, "xbps": true, "portage": true, "slackpkg": true, "opnsense": true, "opnsense-release": true, "pfsense": true, "truenas": true, "nixos": true, "nixos-flake": true, "guix-system": true, "ips": true}

// picked are the package managers a person adds to a system that is not made
// of packages: what they installed was picked by name.
var picked = map[string]bool{"chocolatey": true, "scoop": true}

// helper is a package of Chocolatey that another one brings along, by the
// endings its naming rules give such parts, and Chocolatey's own.
var helper = regexp.MustCompile(`(?i)\.(install|portable|extension|template|hook)$|^chocolatey(-|$)`)

// ofMachine are the kinds that are firmware and drivers.
var ofMachine = map[string]bool{model.FwupdKind: true, model.DellKind: true, model.HPKind: true, model.LenovoKind: true, model.WindowsDriverKind: true}

// ofStore are the kinds whose programs are packaged.
var ofStore = map[string]bool{"msstore": true, "snap": true, "flatpak": true}

// ofBase are packages of the system itself whose names hold a word of online:
// FreeBSD's base system, OpenSSL among it, and the X server's drivers, one of
// which is for VMware's screens.
var ofBase = regexp.MustCompile(`(?i)^(freebsd|dragonfly|xf86|xserver-xorg|xorg-x11-drv)-`)

// kindOf says what a program is and how far it reaches.
func kindOf(name string) (string, int) {
	switch {
	case browsers.MatchString(name) && !engine.MatchString(name):
		return network, 4
	case online.MatchString(name):
		return network, 2
	case drivers.MatchString(name):
		return driver, 2
	}
	return local, 1
}

// tail is the version and the architecture a name ends with, which stand
// beside it anyway.
var tail = regexp.MustCompile(`(?i)([\s-]+(v?\d+(\.\d+)+|x64|x86|\(x(64|86)( edition)?\)|\((64-bit|32-bit)( x(64|86))?\)|\(x(64|86) [a-z]{2,3}(-[a-z]{2})?\)|64-bit|for windows universal))+$`)

// versioned is a version alone at the end of a name, and asides the words
// Microsoft adds to an update's name for whoever hands it out.
var (
	versioned = regexp.MustCompile(` - \d+(\.\d+)+$`)
	// labeled is a label of macOS's own that runs name, version, system and
	// version together: Safari27.3.1SequoiaAuto-27.3.1.
	labeled = regexp.MustCompile(`^(\pL[\pL ]*?)(\d+(?:\.\d+)+)\pL+Auto-[\d.]+$`)
	asides  = regexp.MustCompile(`(?i)( - current channel \(broad\)| \(version [\d.]+\)| - version [\d.]+)`)
)

// title is what one update is called on the page: the program's name, or its
// own where it is one of several of the system or of a group.
func (p Program) title(u model.Update) string {
	if p.Kind != system && p.Kind != group {
		return p.Name
	}
	if t := p.titles[keyOf(u)]; t != "" {
		return t
	}
	_, name := spoken(u.Name)
	return strings.TrimSpace(asides.ReplaceAllString(name, ""))
}

// called is a program's name without what is said beside it.
func called(name string) string {
	short := strings.TrimSpace(tail.ReplaceAllString(name, ""))
	if short == "" {
		return name
	}
	return short
}

// spoken makes a name out of an identifier such as Example.PhotoEditor.1.6:
// the maker, and "Photo Editor 1.6".
func spoken(id string) (maker, name string) {
	if m := labeled.FindStringSubmatch(id); m != nil {
		return "", m[1] + " " + m[2]
	}
	id = strings.TrimPrefix(id, "cask/")
	maker, name, ok := strings.Cut(id, ".")
	if !ok || strings.Contains(id, " ") {
		return "", id
	}
	var b strings.Builder
	runes := []rune(name)
	for i, r := range runes {
		switch {
		case r == '.' && i+1 < len(runes) && unicode.IsDigit(runes[i+1]) && i > 0 && unicode.IsDigit(runes[i-1]):
			b.WriteRune('.')
			continue
		case r == '.':
			b.WriteRune(' ')
			continue
		case i > 0 && unicode.IsUpper(r) && unicode.IsLower(runes[i-1]):
			b.WriteRune(' ')
		}
		b.WriteRune(r)
	}
	return maker, b.String()
}

// Programs are the patches: the system first, then by how far they reach and
// by name, so that each has its place whether or not an update waits for it.
func (h *Home) Programs() []Program {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.report == nil {
		return []Program{}
	}
	return h.programs(h.report)
}

func (h *Home) programs(r *model.Report) []Program {
	var all []*Program
	by := map[string]*Program{}
	add := func(p Program) *Program {
		if p.Updates == nil {
			p.Updates = []string{}
		}
		if p.Parts == nil {
			p.Parts = []string{}
		}
		all = append(all, &p)
		by[p.Key] = &p
		return &p
	}
	name := r.OS
	if r.Asset != nil && r.Asset.System != "" {
		name = strings.TrimPrefix(r.Asset.System, "Microsoft ")
	}
	base := add(Program{Key: "system|", Name: name, Kind: system, Area: 8})
	if r.Asset != nil {
		base.Version = r.Asset.Version
	}
	grouped := func(name, version string) *Program {
		for _, g := range groups {
			if g.is.MatchString(name) {
				p := by["group|"+g.name]
				if p == nil {
					p = add(Program{Key: "group|" + g.name, Name: g.name, Kind: group, Area: 2})
				}
				part := called(name)
				if version != "" {
					part += ", " + version
				}
				p.Parts = append(p.Parts, part)
				return p
			}
		}
		return nil
	}

	apps := map[string]*Program{} // of the Store, by the name shown
	for _, s := range r.Software {
		if s.Kind == updates.KindFile && strings.HasSuffix(s.Name, "/patchbreech") {
			continue // this program, which is not of an unknown source to itself
		}
		// A system that is made of packages has thousands: they are the
		// system, and only what a person would name is a patch of its own.
		// So it is with a codec of the Store, which no menu lists.
		packaged := s.Kind != "windows" && s.Kind != "snap" && s.Kind != "flatpak" && s.Kind != "file" && s.Kind != updates.KindApp && !strings.HasPrefix(s.Name, "cask/")
		kind, area := kindOf(s.Name)
		if packaged && s.App == "" && (kind != network && !picked[s.Kind] || picked[s.Kind] && helper.MatchString(s.Name) || ofBase.MatchString(s.Name)) {
			base.Parts = append(base.Parts, strings.TrimSpace(s.Name+", "+s.Version))
			continue
		}
		if s.Kind == "windows" {
			if p := grouped(s.Name, s.Version); p != nil {
				if s.ID != "" {
					by["winget|"+s.ID] = p
					if p.titles == nil {
						p.titles = map[string]string{}
					}
					p.titles["winget|"+s.ID] = versioned.ReplaceAllString(s.Name, "")
				}
				continue
			}
		}
		if s.Kind == "scoop" {
			s.Name, _ = updates.InstalledFor(s.Name) // its updates name the app alone
		}
		p := Program{Key: Key(s.Kind, s.Name), Name: called(cmp.Or(s.App, strings.TrimPrefix(s.Name, "cask/"))), Version: s.Version, Kind: kind, Area: area, NoSource: s.NoSource}
		switch {
		case picked[s.Kind]:
			p.Way = h.policy(s.Kind, s.Name)
		case s.ID != "":
			p.Key = "winget|" + s.ID
			p.Maker, _, _ = strings.Cut(s.ID, ".")
			p.Way = h.policy("winget", s.ID)
		case ofStore[s.Kind]:
			p.Kind, p.Way = store, h.policy(s.Kind, s.Name)
		case s.NoSource && kind != driver && s.Kind == "windows" && h.sourceOf(s.Name) != "":
			p.Source, p.NoSource, p.Way = h.sourceOf(s.Name), false, h.policy(updates.ReleaseKind, s.Name)
		case s.NoSource && kind != driver, s.Kind == "file":
			p.Kind = unknown
			_, finds := h.machine.(sourcer)
			p.Sourceable = finds && s.Kind == "windows" && s.NoSource
		}
		if kind != driver && kind != system && s.Kind != "file" && !engine.MatchString(s.Name) && h.machine.Removable(s.Kind) {
			p.Removable, p.removal = true, updates.Removal{Kind: s.Kind, Name: s.Name, ID: s.ID, Version: s.Version}
			if s.Kind == "windows" {
				p.removal.Name, p.removal.For = updates.InstalledFor(s.Name)
			}
		}
		if by[p.Key] != nil {
			p.Key += "|" + s.Version // two versions side by side
		}
		added := add(p)
		if s.Kind == updates.StoreKind {
			apps[strings.ToLower(added.Name)] = added
		}
	}

	for _, u := range r.Updates {
		key := keyOf(u)
		p := by[key]
		if p == nil && u.Provider == "winget-user" {
			p = by["winget|"+u.Name]
		}
		if p == nil && u.Provider == updates.ReleaseKind {
			p = by[Key("windows", u.Name)]
		}
		if p == nil && ofSystem[u.Provider] {
			p = base
		}
		if p == nil {
			maker, name := spoken(u.Name)
			// winget updates some of the Store's applications under an ID.
			if u.Provider == "winget" {
				if p = apps[strings.ToLower(maker+" "+name)]; p == nil {
					p = apps[strings.ToLower(name)]
				}
			}
			if p != nil {
				p.Updates = append(p.Updates, key)
				continue
			}
			if p = grouped(name, u.Current); p == nil {
				n := Program{Key: key, Name: called(name), Maker: maker, Version: u.Current, Way: h.policy(u.Provider, u.Name)}
				n.Kind, n.Area = kindOf(name)
				switch {
				case ofMachine[u.Provider]:
					n.Kind, n.Area = driver, 4
				case ofStore[u.Provider]:
					n.Kind = store
				}
				p = add(n)
			}
		}
		p.Updates = append(p.Updates, key)
	}

	slices.SortStableFunc(all, func(a, b *Program) int {
		return cmp.Or(b.Area-a.Area, cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	out := make([]Program, len(all))
	for i, p := range all {
		out[i] = *p
	}
	return out
}
