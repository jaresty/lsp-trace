package applicationinventory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
)

func TestFolderRangeUntimedCustody(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	run := strings.Repeat("f", 64)
	c := FolderRangeCapture{Root: root}
	ref, err := c.Transfer(ctx, 0, run, "plan", "observation", sessionruntime.PrivateDiscoveryOwnedMethods{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := readCaptureReceipt(ctx, root, run, 0, ref)
	if err != nil {
		t.Fatal(err)
	}
	var receipt rangeReceipt
	if json.Unmarshal(raw, &receipt) != nil || receipt.Deadline != 0 || receipt.OwnerDeadline != 0 {
		t.Fatal("caller deadline copied into persisted receipt")
	}
	duplicate := FolderRangeCapture{Root: root}
	if _, err := duplicate.Transfer(context.Background(), 0, run, "plan", "observation", sessionruntime.PrivateDiscoveryOwnedMethods{}); !errors.Is(err, ErrRangeCaptureSpent) {
		t.Fatal("claimed ordinal replayed", err)
	}
	path := filepath.Join(dir, "folder-range-"+run+"-000000")
	if err := os.WriteFile(path, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readCaptureReceipt(ctx, root, run, 0, ref); err == nil {
		t.Fatal("corrupt claim accepted")
	}
	canceled, stop := context.WithCancel(context.Background())
	stop()
	if _, err := c.Transfer(canceled, 1, run, "plan", "observation", sessionruntime.PrivateDiscoveryOwnedMethods{}); err == nil {
		t.Fatal("pre-effect cancellation ignored")
	}
	if _, err := os.Stat(filepath.Join(dir, "folder-range-"+run+"-000001")); !os.IsNotExist(err) {
		t.Fatal("canceled effect created claim", err)
	}
}
