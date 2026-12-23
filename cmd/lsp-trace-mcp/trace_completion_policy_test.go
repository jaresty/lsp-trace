package main

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
)

func assertStoredCompletionPolicy(t *testing.T, root *publication.Root, raw []byte, original graphprovenance.NativeOpened) {
	t.Helper()
	field := []byte(`"completion_policy":"REQUEST_SCOPE_V1",`)
	if bytes.Count(raw, field) != 1 {
		t.Fatal("completion policy field missing or repeated")
	}
	for _, tc := range []struct {
		name, value string
		valid       bool
	}{
		{"unchanged", string(field), true}, {"absent", "", true},
		{"null", `"completion_policy":null,`, false},
		{"empty", `"completion_policy":"",`, false},
		{"unknown", `"completion_policy":"UNKNOWN",`, false},
		{"number", `"completion_policy":1,`, false},
		{"boolean", `"completion_policy":true,`, false},
		{"array", `"completion_policy":[],`, false},
		{"duplicate", string(field) + string(field), false},
		{"case-field", `"Completion_policy":"REQUEST_SCOPE_V1",`, false},
	} {
		t.Run("stored-completion-"+tc.name, func(t *testing.T) {
			changed := bytes.Replace(raw, field, []byte(tc.value), 1)
			stored, err := publication.StoreObjectContext(context.Background(), root, graphprovenance.NativeRecordPrefix, changed)
			if err != nil {
				t.Fatal(err)
			}
			readback, err := publication.ReadObjectExactContext(context.Background(), root, graphprovenance.NativeRecordPrefix, stored)
			if err != nil || !bytes.Equal(changed, readback) {
				t.Fatalf("published mutant exact readback: %v", err)
			}
			gets := 0
			got, err := graphprovenance.OpenNativeRecord(context.Background(), root, stored, graphprovenance.NativeRetentionLimits{}, func(role graphprovenance.NativeObjectRole, _ sourceobject.Identity) {
				if role == graphprovenance.NativeSourceBody {
					t.Fatal("SOURCE_BODY read during semantic replay")
				}
				gets++
			})
			var parentErr *graphprovenance.NativeParentError
			if errors.As(err, &parentErr) {
				t.Fatalf("mutant never reached policy decoder: %v", err)
			}
			if tc.valid {
				if err != nil {
					t.Fatal(err)
				}
				if tc.name == "absent" {
					if got.Views.RequestCompletion != nil || got.Record.Intent.Request.CompletionPolicy != "" {
						t.Fatal("historical absence upgraded")
					}
				} else if !reflect.DeepEqual(original.Views.RequestCompletion, got.Views.RequestCompletion) {
					t.Fatal("stored report replay differs")
				}
			} else if err == nil || gets != 0 {
				t.Fatalf("policy must fail before dependencies: gets=%d err=%v", gets, err)
			}
			if strings.Contains(string(readback), `"request_completion"`) {
				t.Fatal("duplicate completion authority persisted")
			}
			t.Logf("published policy mutant=%s id=%s bytes=%d gets=%d result=%v", tc.name, stored.ID, stored.Bytes, gets, err)
		})
	}
}
