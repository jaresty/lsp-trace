package inventory

import (
	"bytes"
	"testing"
)

func TestRetainedFixtureExactCheckoutBytes(t *testing.T) {
	raw := retainedCarrier(t)
	if bytes.Contains(raw, []byte("\r\n")) || !bytes.Contains(raw, []byte("\n")) {
		t.Fatal("canonical fixture must retain its original LF bytes")
	}
	if _, _, err := RetainedBatch(t.Context(), raw); err != nil {
		t.Fatalf("original fixture rejected: %v", err)
	}
	altered := bytes.ReplaceAll(raw, []byte("\n"), []byte("\r\n"))
	if _, _, err := RetainedBatch(t.Context(), altered); err == nil {
		t.Fatal("CRLF-altered canonical fixture accepted")
	}
}
