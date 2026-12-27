package readablejson

import (
	"bytes"
	"context"
	"testing"
	"unicode/utf8"
)

func TestIndependentReviewInvalidUTF8Carrier(t *testing.T) {
	original := []byte(`{"text":"�"}`)
	encoded, err := Build(context.Background(), original)
	if err != nil {
		t.Fatal(err)
	}
	valid, err := Restore(context.Background(), encoded)
	if err != nil || !bytes.Equal(valid, original) {
		t.Fatal("valid replacement rune changed", err)
	}
	malformedOriginal := bytes.Replace(original, []byte("�"), []byte{0xff}, 1)
	if _, err = Build(context.Background(), malformedOriginal); err == nil {
		t.Fatal("invalid UTF-8 original accepted")
	}
	malformed := bytes.Replace(encoded, []byte("�"), []byte{0xff}, 1)
	if bytes.Equal(encoded, malformed) || utf8.Valid(malformed) {
		t.Fatal("ineffective control")
	}
	restored, err := Restore(context.Background(), malformed)
	if err == nil {
		t.Fatalf("invalid UTF-8 carrier accepted and normalized; exact original recovered=%t", bytes.Equal(restored, original))
	}
}
