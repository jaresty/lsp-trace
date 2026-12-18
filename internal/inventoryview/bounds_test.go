package inventoryview

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestInventoryInputAndOutputBounds(t *testing.T) {
	p := filepath.Join(t.TempDir(), "large.json")
	f, e := os.Create(p)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(MaxInput + 1); e != nil {
		t.Fatal(e)
	}
	f.Close()
	reject(t, p, "overview")
	p = file(t, fixture())
	before, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	var b bytes.Buffer
	if e = Run([]string{p, "overview"}, &b); e != nil {
		t.Fatal(e)
	}
	if !bytes.Contains(b.Bytes(), []byte("Offline inventory")) {
		t.Fatal("human header missing")
	}
	after, e := os.ReadFile(p)
	if e != nil || !bytes.Equal(before, after) {
		t.Fatal("inventory changed")
	}
	if e = Run([]string{p, "overview"}, shortWriter{}); e != io.ErrShortWrite {
		t.Fatalf("short write: %v", e)
	}
}

type shortWriter struct{}

func (shortWriter) Write(b []byte) (int, error) { return len(b) - 1, nil }

// Opt-in, read-only smoke. No private path or source capture is checked in.
func TestInventoryFrozenSmoke(t *testing.T) {
	p := os.Getenv("INVENTORY_READER_SMOKE_FILE")
	if p == "" {
		t.Skip("set INVENTORY_READER_SMOKE_FILE and INVENTORY_READER_SMOKE_SHA256")
	}
	expected := os.Getenv("INVENTORY_READER_SMOKE_SHA256")
	if len(expected) != 64 {
		t.Fatal("explicit expected SHA256 required")
	}
	raw, h, e := read(p)
	if e != nil {
		t.Fatal(e)
	}
	if h != expected {
		t.Fatal("frozen hash mismatch")
	}
	in, e := validate(raw)
	if e != nil {
		t.Fatal(e)
	}
	run(t, p, "overview", "--limit", "1", "--snapshot", h)
	run(t, p, "rationale", "--limit", "1", "--snapshot", h)
	run(t, p, "scope", "--limit", "1", "--snapshot", h)
	for _, v := range in.groups {
		g := obj(v)
		run(t, p, "group", str(g["ID"]), "--limit", "1", "--snapshot", h)
	}
	for a := range in.members {
		run(t, p, "symbol", a, "--snapshot", h)
		run(t, p, "source", a, "--limit", "100", "--snapshot", h)
	}
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	digest := sha256.Sum256(b)
	if hex.EncodeToString(digest[:]) != h {
		t.Fatal("frozen artifact changed")
	}
	t.Logf("read-only smoke: groups=%d members=%d snapshot=%s", len(in.groups), len(in.members), h)
}
