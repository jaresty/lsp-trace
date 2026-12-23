package inventory

import (
	"context"
	"errors"
	"testing"

	"lsp-trace/internal/graph"
	"lsp-trace/internal/sourceobject"
)

func referenceTestLimit(n uint64) *uint64 { return &n }

type referenceTestObjects struct {
	raw  []byte
	gets int
}

func (s *referenceTestObjects) Publish(b []byte) (sourceobject.Identity, error) {
	return sourceobject.Identity{Digest: digest(b), ByteLength: uint64(len(b))}, nil
}
func (s *referenceTestObjects) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	s.gets++
	return sourceobject.Object{Identity: id, Bytes: s.raw}, nil
}

func TestReferenceOptionalQuotaArithmetic(t *testing.T) {
	max := ^uint64(0)
	if exceedsReferenceLimit(max, nil) || !exceedsReferenceLimit(2, referenceTestLimit(1)) {
		t.Fatal("omitted/explicit policy distinction")
	}
	if got, err := referenceReadTotal(max, 0, nil); err != nil || got != max {
		t.Fatal("representable total rejected", err)
	}
	if _, err := referenceReadTotal(max, 1, nil); !errors.Is(err, ErrReferenceLimit) {
		t.Fatal("aggregate overflow accepted", err)
	}
	if _, err := referenceReadTotal(1, 1, referenceTestLimit(1)); !errors.Is(err, ErrReferenceLimit) {
		t.Fatal("explicit aggregate policy ignored", err)
	}
}

func TestReferenceFailureClassification(t *testing.T) {
	if got := referenceFailure(errors.Join(errors.New("provider body copy"), ErrReferenceLimit), nil); got != ErrReferenceLimit.Error() {
		t.Fatal("limit classification hidden", got)
	}
	if got := referenceFailure(errors.New("provider body copy"), nil); got != "reference acquisition failed; inspect retained observations if available" {
		t.Fatal("provider error text leaked", got)
	}
}

func TestReferenceRangeAndAvailability(t *testing.T) {
	raw := []byte("package p\nα🙂Z\nnext\n")
	for _, tc := range []struct {
		encoding   string
		start, end uint32
	}{{"utf-8", 2, 6}, {"utf-16", 1, 3}, {"utf-32", 1, 2}} {
		t.Run(tc.encoding, func(t *testing.T) {
			m := ReferenceMember{ID: "node", URI: "file:///source", Range: graph.Range{Start: graph.Position{Line: 1, Character: tc.start}, End: graph.Position{Line: 1, Character: tc.end}}}
			got, err := referenceRange(m, raw, tc.encoding)
			if err != nil || got != "🙂" {
				t.Fatalf("sourceprojection units changed: %q %v", got, err)
			}
			m.Range.End = graph.Position{Line: 2, Character: 4}
			got, err = referenceRange(m, raw, tc.encoding)
			if err != nil || got != "🙂Z\nnext" {
				t.Fatalf("multiline range changed: %q %v", got, err)
			}
			m.Range.End.Line = 99
			if _, err = referenceRange(m, raw, tc.encoding); err == nil {
				t.Fatal("invalid range accepted")
			}
		})
	}
	store := &referenceTestObjects{raw: []byte{}}
	id := sourceobject.Identity{Digest: digest(nil), ByteLength: 0}
	r := &referenceReader{ctx: context.Background(), deps: ReferenceDependencies{Objects: store, MaxObjectBytes: referenceTestLimit(1), MaxReadBytes: referenceTestLimit(1)}, objects: map[sourceobject.Identity][]byte{}}
	r.encoding = "utf-16"
	m := ReferenceMember{ID: "empty", URI: "file:///empty", Source: &id, Status: "EMPTY"}
	body, err := r.body(m)
	if err != nil || body != "" || store.gets != 1 {
		t.Fatal("empty source was unavailable", err)
	}
	m.Source = nil
	m.Status = "UNAVAILABLE"
	m.Gap = "not supplied"
	if _, err = r.body(m); err != nil || store.gets != 1 {
		t.Fatal("unavailable source fetched", err)
	}
	m.Source = &id
	m.Status = "AVAILABLE"
	store.raw = []byte("forged")
	r.objects = map[sourceobject.Identity][]byte{}
	if _, err = r.body(m); !sourceobject.IsCode(err, sourceobject.CodeCorrupt) {
		t.Fatal("identity bypassed", err)
	}
	if !errors.Is((&Owner{}).validateSnapshotBatch(nil, snapshot{Origin: referenceOrigin}, Batch{}), ErrInvalid) {
		t.Fatal("reference origin accepted missing references")
	}
}
