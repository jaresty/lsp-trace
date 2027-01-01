package inventoryconsumer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/readablejson"
	"os"
	"path/filepath"
	"testing"
)

// codecFile is the same file-operation boundary used by Python IPC and the
// always-running native controls. It has no provider/store capability.
func codecFile(input, output, operation string) error {
	if input == "" || output == "" || input == output {
		return fmt.Errorf("distinct input/output paths required")
	}
	raw, err := os.ReadFile(input)
	if err != nil {
		return err
	}
	switch operation {
	case "restore":
		raw, err = readablejson.Restore(context.Background(), raw)
	case "detail":
		raw, err = RestoreDetail(context.Background(), raw)
	case "build":
		raw, err = readablejson.Build(context.Background(), raw)
	default:
		return fmt.Errorf("unknown test codec operation")
	}
	if err != nil {
		return err
	}
	return os.WriteFile(output, raw, 0600)
}

// Explicit IPC keeps the existing Python protocol. No environment means a real
// file roundtrip, not an empty successful dispatch or an optional test.
func TestConsumerCodecBridge(t *testing.T) {
	input, output, operation := os.Getenv("MINIMAL_CODEC_INPUT"), os.Getenv("MINIMAL_CODEC_OUTPUT"), os.Getenv("MINIMAL_CODEC_OPERATION")
	if input != "" || output != "" || operation != "" {
		if err := codecFile(input, output, operation); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir := t.TempDir()
	input, output = filepath.Join(dir, "input"), filepath.Join(dir, "output")
	raw, err := json.Marshal(map[string]any{"text": "λ\n\"\\<&>\u2028", "nested": []any{json.Number("900719925474099312345"), true, nil}})
	if err != nil {
		t.Fatal(err)
	}
	write := func(b []byte) {
		t.Helper()
		if err := os.WriteFile(input, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func() []byte {
		t.Helper()
		b, err := os.ReadFile(output)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	write(raw)
	if err := codecFile(input, output, "build"); err != nil {
		t.Fatal(err)
	}
	representation := read()
	write(representation)
	if err := codecFile(input, output, "restore"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, read()) {
		t.Fatal("file roundtrip changed canonical bytes")
	}
	detail, err := json.Marshal(struct {
		Version   string
		Structure json.RawMessage
	}{"lsp-trace.inventory-capture-detail.v1", representation})
	if err != nil {
		t.Fatal(err)
	}
	write(detail)
	if err := codecFile(input, output, "detail"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, read()) {
		t.Fatal("typed detail changed canonical bytes")
	}
	for _, tc := range []struct {
		name, in, out, op string
		raw               []byte
	}{
		{"malformed", input, output, "restore", []byte(`{"format":`)},
		{"bad-detail", input, output, "detail", []byte(`{"Version":"wrong","Structure":{}}`)},
		{"unknown", input, output, "unknown", raw},
		{"equal-paths", input, input, "build", raw},
		{"missing-input", "", output, "build", raw},
		{"missing-output", input, "", "build", raw},
		{"missing-operation", input, output, "", raw},
	} {
		t.Run(tc.name, func(t *testing.T) {
			write(tc.raw)
			before := read()
			if err := codecFile(tc.in, tc.out, tc.op); err == nil {
				t.Fatal("invalid file operation accepted")
			}
			if !bytes.Equal(before, read()) {
				t.Fatal("refusal changed output")
			}
			after, err := os.ReadFile(input)
			if err != nil || !bytes.Equal(after, tc.raw) {
				t.Fatal("refusal changed input", err)
			}
		})
	}
}
