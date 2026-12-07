package applicationinventory

import (
	"bytes"
	"context"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"os"
	"path/filepath"
	"runtime/trace"
	"strings"
	"testing"
	"time"
)

// Counts real storage admissions in one isolated transfer. No synthetic clock,
// owner, peer request, or quota scan is substituted for the timed public run.
func TestFolderEmptyTransferStorageCount(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	d := t.TempDir()
	if e := os.Chmod(d, 0700); e != nil {
		t.Fatal(e)
	}
	r, e := publication.OpenRoot(d)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if e = publication.ConfigureStorage(ctx, r, 2<<20); e != nil {
		t.Fatal(e)
	}
	before, e := publication.ReadStorageStatus(ctx, r)
	if e != nil {
		t.Fatal(e)
	}
	dl, _ := ctx.Deadline()
	c := FolderRangeCapture{Root: r, Deadline: dl}
	region := trace.StartRegion(ctx, "test.empty.transfer")
	got, e := c.Transfer(ctx, 0, strings.Repeat("c", 64), "plan", "observed", sessionruntime.PrivateDiscoveryOwnedMethods{})
	region.End()
	if e != nil || got.Used != 32768 {
		t.Fatal(e, got)
	}
	after, e := publication.ReadStorageStatus(ctx, r)
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("transfer reservations=%d new files=%d retired=%d", after.Reservations-before.Reservations, after.Files-before.Files, after.RetirementReservedBytes-before.RetirementReservedBytes)
	if after.Reservations-before.Reservations != 2 || after.Files-before.Files != 2 || after.RetirementReservedBytes != before.RetirementReservedBytes {
		t.Fatal("not one terminal creation")
	}
}

func TestInlineEmptyReceiptCustody(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dl, _ := ctx.Deadline()
	d := t.TempDir()
	if e := os.Chmod(d, 0700); e != nil {
		t.Fatal(e)
	}
	r, e := publication.OpenRoot(d)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	c := FolderRangeCapture{Root: r, Deadline: dl}
	run := strings.Repeat("e", 64)
	v, e := c.Transfer(ctx, 0, run, "plan", "obs", sessionruntime.PrivateDiscoveryOwnedMethods{})
	if e != nil || !v.InlineEmpty {
		t.Fatal(e)
	}
	read := func() error { _, e := readCaptureReceipt(ctx, r, run, 0, v); return e }
	if e = read(); e != nil {
		t.Fatal(e)
	}
	name := filepath.Join(d, "folder-range-"+run+"-000000")
	raw, e := os.ReadFile(name)
	if e != nil {
		t.Fatal(e)
	}
	for _, bad := range [][]byte{append(bytes.Clone(raw), ' '), bytes.Replace(raw, []byte("obs"), []byte("bad"), 1), bytes.Replace(raw, []byte("CAPTURED"), []byte("CLAIMED"), 1)} {
		if e = os.WriteFile(name, bad, 0600); e != nil {
			t.Fatal(e)
		}
		if read() == nil {
			t.Fatal("accepted modified ordinal")
		}
	}
	if e = os.WriteFile(name, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Link(name, name+".alias"); e != nil {
		t.Fatal(e)
	}
	if read() == nil {
		t.Fatal("accepted aliased ordinal")
	}
	if e = os.Remove(name); e != nil {
		t.Fatal(e)
	}
	if read() == nil {
		t.Fatal("missing ordinal fabricated empty capture")
	}
}
