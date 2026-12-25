// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

// Command details writes what Windows shows as the program's details: its
// name, who makes it and its version. The Go linker puts a file with a name
// that ends in _windows_<processor>.syso into the program for that system,
// so the two files it writes stand beside the program's entry point.
//
//	go run ./tools/windows/details
//
// is run from the top of the repository when the version changes. A test
// fails when the files are not of the version the program says it is.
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

func main() {
	for arch := range processors {
		b, err := object(arch, version.Version)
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
		{"FileDescription", "patchbreech: keeps machines' software up to date"},
		{"FileVersion", v},
		{"InternalName", "patchbreech"},
		{"LegalCopyright", "Copyright (C) 2026 SkYn3t Lab. MIT license."},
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

// object is an object file with the one section the resource is in.
func object(arch, v string) ([]byte, error) {
	p, ok := processors[arch]
	if !ok {
		return nil, fmt.Errorf("no such processor: %s", arch)
	}
	data, err := info(v)
	if err != nil {
		return nil, err
	}
	// Three folders within each other, for the kind of resource, its number
	// and its language, then where its bytes are, then the bytes.
	const folder, entry = 16 + 8, 16
	var s bytes.Buffer
	for i, id := range []uint32{16, 1, 0x0409} { // RT_VERSION, 1, American English
		next := uint32((i + 1) * folder)
		if i < 2 {
			next |= 1 << 31 // another folder
		}
		put(&s, uint32(0), uint32(0), uint16(0), uint16(0), uint16(0), uint16(1), id, next)
	}
	put(&s, uint32(3*folder+entry), uint32(len(data)), uint32(0), uint32(0))
	s.Write(data)
	pad(&s)

	const header, section, relocation = 20, 40, 10
	at := uint32(header + section)
	var b bytes.Buffer
	put(&b, p.machine, uint16(1), uint32(0), at+uint32(s.Len())+relocation, uint32(1), uint16(0), uint16(0))
	put(&b, [8]byte{'.', 'r', 's', 'r', 'c'}, uint32(0), uint32(0), uint32(s.Len()), at, at+uint32(s.Len()), uint32(0),
		uint16(1), uint16(0), uint32(0x40000040)) // data that is there from the start, to be read
	b.Write(s.Bytes())
	put(&b, uint32(3*folder), uint32(0), p.relocation) // where the bytes are, from the section's start
	put(&b, [8]byte{'.', 'r', 's', 'r', 'c'}, uint32(0), int16(1), uint16(0), uint8(3), uint8(0))
	put(&b, uint32(4)) // no names longer than eight letters
	return b.Bytes(), nil
}
