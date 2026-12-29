package census

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestStrictManifestDecode(t *testing.T) {
	for name, raw := range map[string][]byte{
		"duplicate": []byte(`{"Version":"a","Version":"b"}`),
		"unknown":   []byte(`{"Future":1}`),
		"trailing":  []byte(`{} {}`),
		"utf8":      []byte("{\"Version\":\"\xff\"}"),
	} {
		t.Run(name, func(t *testing.T) {
			var m Manifest
			if decode(raw, &m) == nil {
				t.Fatal("non-strict manifest accepted")
			}
		})
	}
}
func TestInterruptedReadDoesNotRewrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "census.json")
	raw, _ := json.Marshal(Manifest{Version: Version, Status: "acquiring", Qualification: Qualification})
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	m, err := Read(context.Background(), path, Dependencies{})
	if err != nil || m.Status != "interrupted" {
		t.Fatal(m, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(raw) {
		t.Fatal("interrupted read rewrote state", err)
	}
}
