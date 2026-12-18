//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	ai "lsp-trace/internal/applicationinventory"
)

type retainedStartFailWriter struct{}

func (retainedStartFailWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestRetainedStartInputCancellation(t *testing.T) {
	for _, mode := range []string{"cancelled", "missing-eof", "invalid-utf8", "null", "duplicate-option", "unbounded-timeout"} {
		t.Run(mode, func(t *testing.T) {
			parent, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			destination := filepath.Join(parent, "fresh")
			args := []string{"--store", destination, "--timeout", "1s"}
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			var input io.Reader = strings.NewReader(`{"pinned_seal":{},"interpreter":"a","reviewer":"b"}`)
			switch mode {
			case "cancelled":
				cancel()
			case "missing-eof":
				reader, writer, err := os.Pipe()
				if err != nil {
					t.Fatal(err)
				}
				defer reader.Close()
				defer writer.Close()
				if _, err := writer.Write([]byte(`{"pinned_seal":{},"interpreter":"a","reviewer":"b"}`)); err != nil {
					t.Fatal(err)
				}
				input = reader
			case "invalid-utf8":
				input = bytes.NewReader([]byte{'{', '"', 'x', '"', ':', '"', 255, '"', '}'})
			case "null":
				input = strings.NewReader("null")
			case "duplicate-option":
				args = append(args, "--store", destination)
			case "unbounded-timeout":
				args[len(args)-1] = "61s"
			}
			var out, diagnostic bytes.Buffer
			if code := runCensusStartRetainedContext(ctx, args, input, &out, &diagnostic); code == 0 || out.Len() != 0 {
				t.Fatal("invalid/cancelled input accepted", mode, code)
			}
			if _, err := os.Lstat(destination); !os.IsNotExist(err) {
				t.Fatal("destination initialized", err)
			}
			if mode == "missing-eof" && !bytes.Contains(diagnostic.Bytes(), []byte("DEADLINE_EXCEEDED")) {
				t.Fatal("EOF deadline classification", &diagnostic)
			}
			if mode == "cancelled" && !bytes.Contains(diagnostic.Bytes(), []byte("CANCELLED")) {
				t.Fatal("cancel classification", &diagnostic)
			}
		})
	}
}

func TestRetainedStartPinnedSchema(t *testing.T) {
	for _, pin := range []string{
		`null`, `[]`, `"file"`, `{}`, `{"path":null,"digest":"sha256:0000000000000000000000000000000000000000000000000000000000000000","byte_length":1}`,
		`{"path":"/private/file","digest":null,"byte_length":1}`,
		`{"path":"/private/file","digest":"sha256:0000000000000000000000000000000000000000000000000000000000000000","byte_length":null}`,
		`{"path":"/private/file","digest":"sha256:0000000000000000000000000000000000000000000000000000000000000000","byte_length":-1}`,
		`{"path":"/private/file","digest":"sha256:0000000000000000000000000000000000000000000000000000000000000000","byte_length":1.5}`,
		`{"path":"/private/file","digest":"sha256:0000000000000000000000000000000000000000000000000000000000000000","byte_length":9223372036854775807}`,
		`{"path":"/private/file","digest":"sha256:0000000000000000000000000000000000000000000000000000000000000000","Byte_Length":1}`,
		`{"path":"/private/file","digest":"bad","byte_length":1}`,
	} {
		t.Run(pin, func(t *testing.T) {
			parent, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			destination := filepath.Join(parent, "fresh")
			input := `{"pinned_seal":` + pin + `,"interpreter":"a","reviewer":"b","review_mode":"SUBAGENTS"}`
			var out, diagnostic bytes.Buffer
			if runCensusStartRetainedContext(context.Background(), []string{"--store", destination}, strings.NewReader(input), &out, &diagnostic) == 0 || !bytes.Contains(diagnostic.Bytes(), []byte(`"stage":"input"`)) {
				t.Fatal("malformed pin reached file access", &diagnostic)
			}
			if _, err := os.Lstat(destination); !os.IsNotExist(err) {
				t.Fatal("destination initialized", err)
			}
		})
	}
}

func TestRetainedStartPinDecoration(t *testing.T) {
	task := ai.DurableTask{RunID: "run", TaskID: "task", Schema: "lsp-trace.durable-inventory-task.v3", Status: "PENDING"}
	direct := censusOwnerTask(task, "/private/store")
	if _, exists := direct.Contract.Operations["status"]; exists {
		t.Fatal("unsupported status advertised")
	}
	if direct.Contract.Operations["current_task"][3] != "task" {
		t.Fatal("not task observation")
	}
	twice := censusOwnerTask(direct, "/private/store")
	if !reflect.DeepEqual(direct.Contract.Operations, twice.Contract.Operations) {
		t.Fatal("duplicate pins")
	}
	parent := censusTaskStoreContext(twice, "/private/parent")
	for _, argv := range parent.Contract.Operations {
		if strings.Count(strings.Join(argv, " "), "--publication-root") != 1 || strings.Contains(strings.Join(argv, " "), "--store") {
			t.Fatal("mixed selection", argv)
		}
	}
	// Native task-wide JSON remains encodable after additive decoration.
	if _, err := json.Marshal(parent); err != nil {
		t.Fatal(err)
	}
}
