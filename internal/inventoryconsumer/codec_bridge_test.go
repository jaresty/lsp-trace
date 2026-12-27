package inventoryconsumer

import (
	"context"
	"lsp-trace/internal/readablejson"
	"os"
	"testing"
)

// TestConsumerCodecBridge is a test-binary boundary for the thin Python harness.
// It is not built into the product CLI and has no provider/store capability.
func TestConsumerCodecBridge(t *testing.T) {
	input, output := os.Getenv("MINIMAL_CODEC_INPUT"), os.Getenv("MINIMAL_CODEC_OUTPUT")
	if input == "" && output == "" {
		t.Skip("test-only consumer bridge not selected")
	}
	if input == "" || output == "" || input == output {
		t.Fatal("distinct input/output paths required")
	}
	raw, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	switch os.Getenv("MINIMAL_CODEC_OPERATION") {
	case "restore":
		raw, err = readablejson.Restore(context.Background(), raw)
	case "detail":
		raw, err = RestoreDetail(context.Background(), raw)
	case "build":
		raw, err = readablejson.Build(context.Background(), raw) // Controlled codec fixture generation only.
	default:
		t.Fatal("unknown test codec operation")
	}
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(output, raw, 0600); err != nil {
		t.Fatal(err)
	}
}
