package inventory

import (
	"context"
	"errors"
	"testing"

	"lsp-trace/internal/graph"
	"lsp-trace/internal/sourceobject"
)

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

func TestReferenceByteArithmetic(t *testing.T) {
	max := ^uint64(0)
	for _, pair := range [][2]uint64{{0, 0}, {1, 1}, {max, 0}, {max - 1, 1}, {0, max}} {
		if got, err := referenceReadTotal(pair[0], pair[1]); err != nil || got != pair[0]+pair[1] {
			t.Fatal("representable total rejected", pair, got, err)
		}
	}
	if _, err := referenceReadTotal(max, 1); !errors.Is(err, ErrInvalid) {
		t.Fatal("aggregate overflow accepted", err)
	}
	// Overflow must be checked before lookup, without wrapping or reserving an
	// application quota. Cached identities do not add the same bytes again.
	store := &referenceTestObjects{raw: []byte("ok")}
	id := sourceobject.Identity{Digest: digest(store.raw), ByteLength: 2}
	r := &referenceReader{ctx: context.Background(), deps: ReferenceDependencies{Objects: store}, objects: map[sourceobject.Identity][]byte{}, used: max - 1}
	if _, err := r.Get(id); !errors.Is(err, ErrInvalid) || store.gets != 0 || r.used != max-1 {
		t.Fatal("overflow reached lookup or changed accounting", err)
	}
	r.used = max - 2
	for range 2 {
		if _, err := r.Get(id); err != nil {
			t.Fatal("representable or cached read rejected", err)
		}
	}
	if r.used != max || store.gets != 1 {
		t.Fatal("distinct object accounting changed")
	}
}

func TestReferenceCanceledBatch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReferenceBatch(ctx, nil, ReferenceDependencies{}); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled input reached dependency validation or decode", err)
	}
}

func TestReferenceFailureClassification(t *testing.T) {
	if got := referenceFailure(errors.Join(errors.New("provider body copy"), &sourceobject.Error{Code: sourceobject.CodeLimit}), nil); got != "inventory reference object: LIMIT" {
		t.Fatal("injected bounded-store failure classification hidden", got)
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
	r := &referenceReader{ctx: context.Background(), deps: ReferenceDependencies{Objects: store}, objects: map[sourceobject.Identity][]byte{}}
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
