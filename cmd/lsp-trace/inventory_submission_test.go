package main

import (
	"bytes"
	"context"
	"encoding/json"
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
	path      string
	afterSave func()
	readErr   error
	reads     int
	receipt   inv.Receipt
}

func (f *submissionFixture) Submit(_ context.Context, _ inv.RunID, _ inv.TaskID, _ inv.Revision, answer inv.Answer) (inv.Receipt, error) {
	raw, err := json.Marshal(answer)
	if err == nil {
		err = os.WriteFile(f.path, raw, 0600)
	}
	if err != nil {
		return f.receipt, err
	}
	if f.afterSave != nil {
		f.afterSave()
	}
	return f.receipt, nil
}

// Retained for acquisition's separate PostAssignmentError test, and as a tripwire:
// a successful submission must not read or leak this unrelated description.
func (f *submissionFixture) ReadContext(_ context.Context, _ inv.RunID, _ inv.Selection) (inv.View, error) {
	f.reads++
	return inv.View{Status: "unrelated-description-secret"}, f.readErr
}

type failingReceiptWriter struct{ calls int }

func (w *failingReceiptWriter) Write([]byte) (int, error) { w.calls++; return 0, io.ErrClosedPipe }

type countingReceiptWriter struct {
	bytes.Buffer
	calls  int
	cancel context.CancelFunc
}

func (w *countingReceiptWriter) Write(p []byte) (int, error) {
	w.calls++
	n, err := w.Buffer.Write(p)
	if w.cancel != nil {
		w.cancel()
	}
	return n, err
}

// respond and submit share this production function; these cases isolate save,
// cancellation and delivery without introducing any store/provider test hook.
func TestInventorySubmissionReceipt(t *testing.T) {
	for _, failure := range []string{"none", "cancel-after-save", "cancel-during-output", "save", "output", "output-after-cancel"} {
		t.Run(failure, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f := &submissionFixture{path: filepath.Join(t.TempDir(), "answer.json"), receipt: inv.Receipt{Assignment: "fence", Task: "task", Revision: 1, Current: &inv.IndexEntry{Evidence: "evidence", Task: inv.Task{ID: "review", Revision: 1, Kind: "review"}, CandidateID: "candidate", Pending: true}}}
			if failure == "cancel-after-save" || failure == "output-after-cancel" {
				f.afterSave = cancel
			}
			if failure == "save" {
				f.path = t.TempDir()
			}
			answer := inv.Answer{Assignment: "fence", Actor: "author", Description: []byte(`{"verdict":"ABSTAINED"}`)}
			var stderr bytes.Buffer
			out := &countingReceiptWriter{}
			var writer io.Writer = out
			broken := &failingReceiptWriter{}
			if failure == "output" || failure == "output-after-cancel" {
				writer = broken
			}
			if failure == "cancel-during-output" {
				out.cancel = cancel
			}
			code := runInventorySubmission(ctx, f, "directory", "run", "task", 1, answer, writer, &stderr)
			if f.reads != 0 {
				t.Errorf("submission read unrelated context: %d", f.reads)
			}
			if failure == "save" {
				if code != 1 || out.calls != 0 || !strings.Contains(stderr.String(), "submission failed:") || strings.Contains(stderr.String(), "accepted") {
					t.Fatalf("failed save acknowledged: code=%d out=%s err=%s", code, &out.Buffer, &stderr)
				}
				return
			}
			raw, err := os.ReadFile(f.path)
			wantRaw, _ := json.Marshal(answer)
			if err != nil || !bytes.Equal(raw, wantRaw) {
				t.Fatalf("not durably submitted: %s %v", raw, err)
			}
			if failure == "output" || failure == "output-after-cancel" {
				if code != 1 || broken.calls != 1 || !strings.Contains(stderr.String(), "submission accepted; receipt output failed (delivery not guaranteed):") {
					t.Fatalf("output failure retried or hidden: %d %d %s", code, broken.calls, &stderr)
				}
				return
			}
			if failure == "none" {
				if code != 0 || stderr.Len() != 0 {
					t.Errorf("success failed: %d %s", code, &stderr)
				}
			} else if code != 1 || !strings.Contains(stderr.String(), "submission accepted; post-submission context failed:") {
				t.Errorf("cancellation classification: %d %s", code, &stderr)
			}
			if out.calls != 1 {
				t.Errorf("output attempts: %d", out.calls)
			}
			if bytes.Contains(out.Bytes(), []byte("unrelated-description-secret")) {
				t.Error("unrelated description leaked")
			}
			// Independent wire schema: adding a field to the production type must fail.
			var got struct {
				Accepted  bool
				Receipt   inv.Receipt
				Directory string
			}
			decoder := json.NewDecoder(bytes.NewReader(out.Bytes()))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&got); err != nil {
				t.Fatal("narrow accepted receipt missing or malformed", err)
			}
			if err := decoder.Decode(new(any)); err != io.EOF {
				t.Fatal("duplicate JSON acknowledgement", err)
			}
			var keys map[string]json.RawMessage
			if err := json.Unmarshal(out.Bytes(), &keys); err != nil || len(keys) != 3 {
				t.Fatal("success schema is not exactly three fields", keys, err)
			}
			if !got.Accepted || got.Receipt.Assignment != "fence" || got.Receipt.Task != "task" || got.Receipt.Current == nil || got.Receipt.Current.CandidateID != "candidate" || got.Directory != "directory" {
				t.Fatalf("acceptance/receipt lost: %+v", got)
			}
		})
	}
}
