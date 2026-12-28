// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package window

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// ico makes an icon file of one picture, two points wide.
func ico(t *testing.T) []byte {
	p := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	p.SetNRGBA(0, 0, color.NRGBA{R: 1, G: 2, B: 3, A: 200})
	p.SetNRGBA(1, 0, color.NRGBA{R: 9, G: 8, B: 7, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, p); err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 22)
	head[2], head[4] = 1, 1
	binary.LittleEndian.PutUint32(head[14:], uint32(b.Len()))
	binary.LittleEndian.PutUint32(head[18:], 22)
	return append(head, b.Bytes()...)
}

func TestThePicturesOfTheTray(t *testing.T) {
	file := ico(t)
	for first, want := range map[bool][]byte{true: {200, 1, 2, 3, 255, 9, 8, 7}, false: {1, 2, 3, 200, 9, 8, 7, 255}} {
		got, err := sizes(file, first)
		if err != nil || len(got) != 1 || got[0][0] != 2 || got[0][1] != 1 || !bytes.Equal(got[0][2].([]byte), want) {
			t.Errorf("transparency first %v: %v, %v", first, got, err)
		}
	}
	for n := range len(file) {
		if _, err := sizes(file[:n], true); err == nil {
			t.Fatalf("an icon cut short at %d was taken", n)
		}
	}
}
