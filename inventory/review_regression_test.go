package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/census"
	"lsp-trace/internal/readablejson"
	"os"
	"testing"
)

// Maintained from the independent review's exact reproduction; no live provider.
func checkReviewEvidencePages(t *testing.T, o *Owner, run RunID) {
	t.Helper()
	reader, err := o.referenceReader(context.Background())
	if err != nil {
		t.Fatal("retained correspondence control", err)
	}
	native, err := census.InspectCaptureReference(context.Background(), reader.capture.Capture, census.Dependencies{Artifacts: reader.deps.Artifacts, Objects: reader.deps.Objects})
	if err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(native)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(o.path)
	if err != nil {
		t.Fatal(err)
	}
	q := StructureRequest{Kind: "evidence", Page: PageRequest{Size: 1}}
	var raw []byte
	count := 0
	revision := ""
	firstCursor := ""
	seen := map[string]bool{}
	for {
		got, err := o.ReadContext(context.Background(), run, Selection{StructureRead: &q})
		if err != nil {
			t.Fatal("retained evidence refused", err)
		}
		if got.ReferenceEvidence != nil || got.Source != nil || len(got.Structure.Proposal) != 0 {
			t.Fatal("implicit expanded evidence")
		}
		if o.state.Partition == nil && (got.Structure.Partition != "" || got.Structure.Detail != nil || len(got.Structure.Communities) != 0 || got.Next != nil) {
			t.Fatal("fabricated partition/task")
		}
		if revision == "" {
			revision = got.Page.Revision
			firstCursor = got.Page.Next
		}
		if revision != got.Page.Revision {
			t.Fatal("changed revision")
		}
		for _, p := range got.Structure.Parts {
			if p.Section != "evidence" || p.Offset != len(raw) {
				t.Fatal("offset/section")
			}
			raw = append(raw, p.Content...)
			count++
		}
		if got.Page.Next == "" {
			if count != got.Page.Total {
				t.Fatal("part count")
			}
			break
		}
		if seen[got.Page.Next] {
			t.Fatal("repeated cursor")
		}
		seen[got.Page.Next] = true
		q.Page.After = got.Page.Next
	}
	got, err := readablejson.Restore(context.Background(), raw)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatal("explicit evidence exactness", err)
	}
	if firstCursor == "" {
		t.Fatal("fixture did not exercise continuation")
	}
	// Same content with a distinct retained acquisition must not reuse the cursor.
	copyReader := *reader
	copyRef := *reader.ref
	copyRef.Acquisition.ID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	copyReader.ref = &copyRef
	if _, _, err = copyReader.structurePage(StructureRequest{Kind: "evidence", Page: PageRequest{After: firstCursor}}); !errors.Is(err, ErrStale) {
		t.Fatal("cursor did not bind acquisition", err)
	}
	after, err := os.ReadFile(o.path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("evidence read changed snapshot", err)
	}
	t.Logf("exact explicit evidence: status=%s original=%d readable=%d parts=%d", o.state.Status, len(want), len(raw), count)
}

func TestIndependentReviewEvidencePages(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, v := startGroupFixture(t, b, deps, nil)
	if v.Status != "ready" {
		t.Fatal(v.Failure)
	}
	checkReviewEvidencePages(t, o, run)
}

func TestIndependentReviewFailedEvidenceAccess(t *testing.T) {
	for _, status := range []string{"failed", "canceled"} {
		t.Run(status, func(t *testing.T) {
			b, deps, _ := sourceBatch(t)
			o, run, v := startGroupFixture(t, b, deps, errors.New("controlled cleanup failure"))
			if v.Status != "failed" || o.state.Partition != nil {
				t.Fatal("bad control")
			}
			if status == "canceled" {
				if err := o.Cancel(run); err != nil {
					t.Fatal(err)
				}
			}
			reopened, err := ReopenReferenceContext(context.Background(), o.path, deps)
			if err != nil {
				t.Fatal(err)
			}
			if reopened.state.Status != status || reopened.state.Partition != nil {
				t.Fatal("failed/canceled reopen fabricated partition")
			}
			checkReviewEvidencePages(t, reopened, run)
			for _, q := range []StructureRequest{{Kind: "communities"}, {Kind: "roots"}, {Kind: "members"}, {Kind: "detail"}, {Kind: "unknown"}, {Kind: "evidence", Community: "unknown"}} {
				if _, err := reopened.ReadContext(context.Background(), run, Selection{StructureRead: &q}); !errors.Is(err, ErrInvalid) {
					t.Fatal("invalid/partition-required mode admitted", q, err)
				}
			}
			if _, err := reopened.ReadContext(context.Background(), run, Selection{Structure: true}); !errors.Is(err, ErrInvalid) {
				t.Fatal("implicit no-partition Structure admitted", err)
			}
		})
	}
}
