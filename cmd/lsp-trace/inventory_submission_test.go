package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	inv "lsp-trace/inventory"
)

// Controlled persistence seam, not a provider or real inventory. Cancel only
// after the answer has been written successfully, never before the save.
type submissionFixture struct {
	path                 string
	afterSave, afterRead func()
	readErr              error
	reads                int
	selection            inv.Selection
	receipt              inv.Receipt
}

func (f *submissionFixture) Submit(_ context.Context, _ inv.RunID, _ inv.TaskID, _ inv.Revision, answer inv.Answer) (inv.Receipt, error) {
	raw, err := json.Marshal(answer)
	if err == nil {
		err = os.WriteFile(f.path, raw, 0600)
	}
	if err != nil {
		// Identifying fields in a failed Submit result are not acceptance.
		return f.receipt, err
	}
	if f.afterSave != nil {
		f.afterSave()
	}
	return f.receipt, nil
}
func (f *submissionFixture) ReadContext(ctx context.Context, run inv.RunID, selection inv.Selection) (inv.View, error) {
	f.reads++
	f.selection = selection
	if f.readErr != nil {
		return inv.View{Status: "partial-invalid-view"}, f.readErr
	}
	if err := ctx.Err(); err != nil {
		return inv.View{}, err
	}
	if f.afterRead != nil {
		f.afterRead()
	}
	return inv.View{Run: run, Status: "ready"}, nil
}

type failingReceiptWriter struct{ calls int }

func (w *failingReceiptWriter) Write([]byte) (int, error) { w.calls++; return 0, io.ErrClosedPipe }

type cancelReceiptWriter struct {
	io.Writer
	cancel context.CancelFunc
}

func (w cancelReceiptWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	w.cancel()
	return n, err
}

// respond and submit dispatch to this same production function, with no output
// mode flag. Tests exercise the persistence/presentation boundary without a CLI
// store hook, external provider, or real inventory.
func TestInventorySubmissionReceipt(t *testing.T) {
	for _, failure := range []string{"none", "cancel-after-save", "read-admission", "cancel-after-read", "cancel-during-output", "save", "output"} {
		t.Run(failure, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f := &submissionFixture{path: filepath.Join(t.TempDir(), "answer.json"), receipt: inv.Receipt{Assignment: "fence", Task: "task", Revision: 1, Current: &inv.IndexEntry{Evidence: "evidence", Task: inv.Task{ID: "review", Revision: 1, Kind: "review"}, CandidateID: "candidate", Pending: true}}}
			switch failure {
			case "cancel-after-save":
				f.afterSave = cancel
			case "read-admission":
				f.readErr = errors.New("injected view admission failure")
			case "cancel-after-read":
				f.afterRead = cancel
			case "save":
				f.path = t.TempDir()
			}
			answer := inv.Answer{Assignment: "fence", Actor: "author", Description: []byte(`{"verdict":"ABSTAINED"}`)}
			var out, stderr bytes.Buffer
			var writer io.Writer = &out
			broken := &failingReceiptWriter{}
			if failure == "output" {
				writer = broken
			} else if failure == "cancel-during-output" {
				writer = cancelReceiptWriter{Writer: &out, cancel: cancel}
			}
			code := runInventorySubmission(ctx, f, "directory", "run", "task", 1, answer, writer, &stderr)
			if failure == "save" {
				if code != 1 || out.Len() != 0 || f.reads != 0 || !strings.Contains(stderr.String(), "submission failed:") || strings.Contains(stderr.String(), "accepted") {
					t.Fatalf("failed save acknowledged: code=%d out=%s err=%s reads=%d", code, &out, &stderr, f.reads)
				}
				return
			}
			raw, err := os.ReadFile(f.path)
			wantRaw, _ := json.Marshal(answer)
			if err != nil || !bytes.Equal(raw, wantRaw) {
				t.Fatalf("not durably submitted: %s %v", raw, err)
			}
			if f.reads != 1 || !f.selection.Grouping {
				t.Fatal("read contract changed", f.reads, f.selection)
			}
			if failure == "output" {
				if code != 1 || broken.calls != 1 || !strings.Contains(stderr.String(), "delivery not guaranteed") {
					t.Fatalf("output failure retried or hidden: %d %d %s", code, broken.calls, &stderr)
				}
				return
			}
			postFailure := failure != "none" && failure != "cancel-during-output"
			if failure == "cancel-during-output" {
				if code != 1 || !strings.Contains(stderr.String(), "submission accepted; post-submission context failed:") {
					t.Errorf("late cancellation classification: %d %s", code, &stderr)
				}
			} else if postFailure {
				if code != 1 || !strings.Contains(stderr.String(), "submission accepted; post-submission presentation failed:") {
					t.Errorf("failure classification: %d %s", code, &stderr)
				}
			} else if code != 0 || stderr.Len() != 0 {
				t.Errorf("success failed: %d %s", code, &stderr)
			}
			var got inventorySubmissionResult
			decoder := json.NewDecoder(&out)
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&got); err != nil {
				t.Fatal("accepted receipt missing or malformed", err)
			}
			if err := decoder.Decode(new(any)); err != io.EOF {
				t.Fatal("duplicate JSON acknowledgement", err)
			}
			if !got.Accepted || got.Receipt.Assignment != "fence" || got.Receipt.Task != "task" || got.Receipt.Current == nil || got.Receipt.Current.CandidateID != "candidate" || got.Directory != "directory" {
				t.Fatalf("acceptance/receipt lost: %+v", got)
			}
			if postFailure {
				if got.View != nil || got.PostSubmissionError == "" {
					t.Fatalf("failed view/error distinction lost: %+v", got)
				}
			} else if got.View == nil || got.View.Status != "ready" || got.View.Run != "run" || got.PostSubmissionError != "" {
				t.Fatalf("successful view lost: %+v", got)
			}
		})
	}
}
