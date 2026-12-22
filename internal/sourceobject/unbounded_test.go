package sourceobject

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

func TestSourceObjectUnboundedAndLegacyBounded(t *testing.T) {
	_, bounded := testStore(t, 1)
	unbounded, err := NewUnbounded(bounded.root)
	if err != nil {
		t.Fatal(err)
	}
	if !unbounded.unbounded || unbounded.maxBytes != 0 {
		t.Fatal("unbounded implemented as quota sentinel")
	}
	raw := []byte{0, 255, 'x'}
	id, err := unbounded.Publish(raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := unbounded.Get(id)
	if err != nil || !bytes.Equal(got.Bytes, raw) {
		t.Fatal("no-quota roundtrip", err)
	}
	if _, err = bounded.Publish(raw); !IsCode(err, CodeLimit) {
		t.Fatal("bounded publish changed", err)
	}
	if _, err = bounded.Get(id); !IsCode(err, CodeLimit) {
		t.Fatal("bounded read changed", err)
	}
	if _, err = New(bounded.root, 0); !IsCode(err, CodePolicy) {
		t.Fatal("legacy zero bound changed", err)
	}
	if _, err = NewUnbounded(nil); !IsCode(err, CodePolicy) {
		t.Fatal("root not required", err)
	}
	bad := id
	bad.ByteLength++
	if _, err = unbounded.Get(bad); !IsCode(err, CodeCorrupt) {
		t.Fatal("declared length mismatch classification", err)
	}
	if _, err = unbounded.Get(identity([]byte("missing"))); !IsCode(err, CodeMissing) {
		t.Fatal("missing classification", err)
	}
	empty, err := unbounded.Publish([]byte{})
	if err != nil {
		t.Fatal(err)
	}
	if object, err := unbounded.Get(empty); err != nil || len(object.Bytes) != 0 {
		t.Fatal("empty unavailable", err)
	}
}
func TestSourceObjectUnboundedArithmetic(t *testing.T) {
	bound := uint64(^uint(0)>>1) - uint64(headerBytes+envelopeHashBytes) - 1
	if !representableSourceLength(bound) || representableSourceLength(bound+1) || representableSourceLength(math.MaxUint64) {
		t.Fatal("machine envelope arithmetic")
	}
	_, bounded := testStore(t, 1)
	store, err := NewUnbounded(bounded.root)
	if err != nil {
		t.Fatal(err)
	}
	id := identity(nil)
	id.ByteLength = math.MaxUint64
	if _, err = store.Get(id); !IsCode(err, CodeLimit) {
		t.Fatal("unrepresentable identity admitted", err)
	}
	raw := encode([]byte("x"))
	binary.BigEndian.PutUint64(raw[len(objectMagic):headerBytes], math.MaxUint64)
	if _, err = decode(raw, 0); !IsCode(err, CodeCorrupt) {
		t.Fatal("length addition overflow", err)
	}
}
