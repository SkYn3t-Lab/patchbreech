package main

// Tests written by a second reader of the PostgreSQL client, each one for
// something the client did wrong or might have: a pretend server does what
// a real one will not do on demand.

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	mrand "math/rand"
	"runtime"
	"testing"
)

// A length is four bytes anyone can send. The memory for a message is taken
// as its bytes arrive, not all at once on the word of its first five.
func TestPgReviewLengthClaim(t *testing.T) {
	claim := []byte{'D', 0x20, 0, 0, 4, 1, 2, 3} // 512 MB claimed, three bytes sent
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, _, err := pgReadMessage(bufio.NewReader(bytes.NewReader(claim)))
	runtime.ReadMemStats(&after)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("a message cut short: %v", err)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > 8<<20 {
		t.Errorf("%d MB were taken for a message of which three bytes arrived", took>>20)
	}

	// A large message that does arrive is read whole and unchanged.
	body := make([]byte, 5<<20+7)
	mrand.New(mrand.NewSource(1)).Read(body)
	msg := append(binary.BigEndian.AppendUint32([]byte{'D'}, uint32(len(body)+4)), body...)
	kind, got, err := pgReadMessage(bufio.NewReader(bytes.NewReader(msg)))
	if err != nil || kind != 'D' || !bytes.Equal(got, body) {
		t.Errorf("a message of %d bytes came back as %d bytes of type %q: %v", len(body), len(got), kind, err)
	}
}
