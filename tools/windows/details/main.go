// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Command details writes what Windows shows as the program's details: its
// name, who makes it, its version and its icon, and the manifest that has no
// console window open with it. The Go linker puts a file with a name
// that ends in _windows_<processor>.syso into the program for that system,
// so the two files it writes stand beside the program's entry point.
//
//	go run ./tools/windows/details
//
// is run from the top of the repository when the version or the icon changes.
// A test fails when the files are not of the version the program says it is.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// processors are those the program is built for on Windows: the number the
// object file names each by, and the kind of relocation that stands for an
// address counted from where the program is loaded.
var processors = map[string]struct{ machine, relocation uint16 }{
	"amd64": {0x8664, 3}, // IMAGE_FILE_MACHINE_AMD64, IMAGE_REL_AMD64_ADDR32NB
	"arm64": {0xaa64, 2}, // IMAGE_FILE_MACHINE_ARM64, IMAGE_REL_ARM64_ADDR32NB
}

// picture is the program's icon, which tools/home-icons.py draws.
var picture = filepath.Join("cmd", "patchbreech", "patchbreech.ico")

func main() {
	ico, err := os.ReadFile(picture)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for arch := range processors {
		b, err := object(arch, version.Version, ico)
		if err == nil {
			err = os.WriteFile(fileOf(arch), b, 0o644)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}

func fileOf(arch string) string {
	return filepath.Join("cmd", "patchbreech", "details_windows_"+arch+".syso")
}

// said is what is shown, in the order Windows' own tools write it.
func said(v string) [][2]string {
	return [][2]string{
		{"CompanyName", "SkYn3t Lab"},
		{"FileDescription", "patchbreech"},
		{"FileVersion", v},
		{"InternalName", "patchbreech"},
		{"LegalCopyright", "Copyright (C) 2026 SkYn3t Lab. patchbreech License 1.0."},
		{"OriginalFilename", "patchbreech.exe"},
		{"ProductName", "patchbreech"},
		{"ProductVersion", v},
	}
}

func put(b *bytes.Buffer, values ...any) {
	for _, v := range values {
		binary.Write(b, binary.LittleEndian, v)
	}
}

func pad(b *bytes.Buffer) {
	for b.Len()%4 != 0 {
		b.WriteByte(0)
	}
}

// block is one part of a VERSIONINFO resource: three lengths, a name, a
// value, and the parts within it, each beginning at a multiple of four.
func block(name string, text bool, value []byte, within ...[]byte) []byte {
	var b bytes.Buffer
	length, kind := len(value), uint16(0)
	if text {
		length, kind = len(value)/2, 1
	}
	put(&b, uint16(0), uint16(length), kind, utf16.Encode([]rune(name+"\x00")))
	pad(&b)
	b.Write(value)
	for _, w := range within {
		pad(&b)
		b.Write(w)
	}
	out := b.Bytes()
	binary.LittleEndian.PutUint16(out, uint16(len(out)))
	return out
}

func wide(s string) []byte {
	var b bytes.Buffer
	put(&b, utf16.Encode([]rune(s+"\x00")))
	return b.Bytes()
}

// numbers are the four a version has on Windows.
func numbers(v string) (high, low uint32, err error) {
	var n [4]uint32
	parts := strings.Split(v, ".")
	if len(parts) > 4 {
		return 0, 0, fmt.Errorf("%q has more than four numbers", v)
	}
	for i, p := range parts {
		x, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return 0, 0, fmt.Errorf("%q is no version Windows can hold: %w", v, err)
		}
		n[i] = uint32(x)
	}
	return n[0]<<16 | n[1], n[2]<<16 | n[3], nil
}

// info is the VERSIONINFO resource.
func info(v string) ([]byte, error) {
	high, low, err := numbers(v)
	if err != nil {
		return nil, err
	}
	var fixed bytes.Buffer
	put(&fixed, uint32(0xfeef04bd), uint32(0x00010000), high, low, high, low,
		uint32(0x3f), uint32(0), // which flags count, and none is set
		uint32(0x00040004), uint32(1), uint32(0), // for Windows NT, an application
		uint32(0), uint32(0)) // no date
	var strs [][]byte
	for _, s := range said(v) {
		strs = append(strs, block(s[0], true, wide(s[1])))
	}
	// American English, in Unicode.
	var language bytes.Buffer
	put(&language, uint16(0x0409), uint16(0x04b0))
	return block("VS_VERSION_INFO", false, fixed.Bytes(),
		block("StringFileInfo", true, nil, block("040904b0", true, nil, strs...)),
		block("VarFileInfo", true, nil, block("Translation", false, language.Bytes()))), nil
}

// manifest has Windows open no console for the program when it is started from
// the Start menu or by the service. In a terminal it uses that terminal as
// before. Windows heeds it since build 26100; an older one shows the console.
// https://learn.microsoft.com/windows/console/console-allocation-policy
const manifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <application>
    <windowsSettings>
      <consoleAllocationPolicy xmlns="http://schemas.microsoft.com/SMI/2024/WindowsSettings">detached</consoleAllocationPolicy>
    </windowsSettings>
  </application>
</assembly>
`

// resource is one thing within the program: its kind, its number among those
// of the kind, and its bytes.
type resource struct {
	kind, id uint32
	data     []byte
}

// The kinds, as Windows numbers them.
const (
	rtIcon      = 3
	rtGroupIcon = 14
	rtVersion   = 16
	rtManifest  = 24
)

// icons are the pictures of an .ico file as resources, and the list of them
// that makes them one icon. The list is the file's own, with a number in the
// place of where each picture is in the file.
func icons(ico []byte) ([]resource, error) {
	le := binary.LittleEndian
	if len(ico) < 6 || le.Uint16(ico[2:]) != 1 || len(ico) < 6+16*int(le.Uint16(ico[4:])) {
		return nil, fmt.Errorf("the icon is no .ico file")
	}
	list := bytes.NewBuffer(bytes.Clone(ico[:6]))
	var out []resource
	for i := range int(le.Uint16(ico[4:])) {
		e := ico[6+16*i:][:16]
		long, from := int(le.Uint32(e[8:])), int(le.Uint32(e[12:]))
		if from+long > len(ico) {
			return nil, fmt.Errorf("picture %d of the icon is cut off", i+1)
		}
		list.Write(e[:12])
		put(list, uint16(i+1))
		out = append(out, resource{rtIcon, uint32(i + 1), ico[from : from+long]})
	}
	return append(out, resource{rtGroupIcon, 1, list.Bytes()}), nil
}

// object is an object file with the one section the resources are in.
func object(arch, v string, ico []byte) ([]byte, error) {
	p, ok := processors[arch]
	if !ok {
		return nil, fmt.Errorf("no such processor: %s", arch)
	}
	data, err := info(v)
	if err != nil {
		return nil, err
	}
	all, err := icons(ico)
	if err != nil {
		return nil, err
	}
	all = append(all, resource{rtVersion, 1, data}, resource{rtManifest, 1, []byte(manifest)})

	// Folders within each other, for the kind of resource, its number and its
	// language, then where the bytes of each are, then the bytes. Kinds and
	// numbers have to rise, and they do in the order above.
	const folder, entry = 16, 8
	const inside = 1 << 31 // what is pointed at is another folder
	var kinds []uint32
	count := map[uint32]int{}
	for _, r := range all {
		if count[r.kind]++; count[r.kind] == 1 {
			kinds = append(kinds, r.kind)
		}
	}
	var s bytes.Buffer
	open := func(entries int) {
		put(&s, uint32(0), uint32(0), uint16(0), uint16(0), uint16(0), uint16(entries))
	}
	numbersAt := folder + entry*len(kinds)
	languagesAt := numbersAt + folder*len(kinds) + entry*len(all)
	wheresAt := languagesAt + (folder+entry)*len(all)
	open(len(kinds))
	at := numbersAt
	for _, k := range kinds {
		put(&s, k, uint32(at)|inside)
		at += folder + entry*count[k]
	}
	i := 0
	for _, k := range kinds {
		open(count[k])
		for range count[k] {
			put(&s, all[i].id, uint32(languagesAt+(folder+entry)*i)|inside)
			i++
		}
	}
	const where = 16
	for i := range all {
		open(1)
		put(&s, uint32(0x0409), uint32(wheresAt+where*i)) // American English
	}
	at = wheresAt + where*len(all)
	for _, r := range all {
		put(&s, uint32(at), uint32(len(r.data)), uint32(0), uint32(0))
		at += (len(r.data) + 3) &^ 3
	}
	for _, r := range all {
		s.Write(r.data)
		pad(&s)
	}

	const header, section, relocation = 20, 40, 10
	from := uint32(header + section)
	relocations := from + uint32(s.Len())
	var b bytes.Buffer
	put(&b, p.machine, uint16(1), uint32(0), relocations+uint32(relocation*len(all)), uint32(1), uint16(0), uint16(0))
	put(&b, [8]byte{'.', 'r', 's', 'r', 'c'}, uint32(0), uint32(0), uint32(s.Len()), from, relocations, uint32(0),
		uint16(len(all)), uint16(0), uint32(0x40000040)) // data that is there from the start, to be read
	b.Write(s.Bytes())
	for i := range all {
		put(&b, uint32(wheresAt+where*i), uint32(0), p.relocation) // where the bytes are, from the section's start
	}
	put(&b, [8]byte{'.', 'r', 's', 'r', 'c'}, uint32(0), int16(1), uint16(0), uint8(3), uint8(0))
	put(&b, uint32(4)) // no names longer than eight letters
	return b.Bytes(), nil
}
