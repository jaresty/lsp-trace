package graphprovenance

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/publication"
)

func TestNativeIntentPoliciesArePersistedAndRequired(t *testing.T) {
	in, _ := nativeFixture(t)
	_, root := nativeRoot(t)
	parent, err := CaptureNativeRecord(context.Background(), root, in, NativeRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	opened, err := OpenNativeRecord(context.Background(), root, parent, NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if opened.Record.Intent.Request.RootTraversalPolicy != acquisition.CensusFrontiersV1 || opened.Record.Intent.Request.CompletionPolicy != acquisition.CensusEvidenceV1 || opened.Views.RequestCompletion != nil {
		t.Fatal("native census intent changed or trace completion fabricated")
	}
	for _, field := range []string{"root traversal", "completion"} {
		t.Run(field, func(t *testing.T) {
			record := opened.Record
			if field == "completion" {
				record.Intent.Request.CompletionPolicy = ""
			} else {
				record.Intent.Request.RootTraversalPolicy = ""
			}
			raw, err := json.Marshal(record)
			if err != nil {
				t.Fatal(err)
			}
			// A separate immutable object, never an overwrite or upgrade of the parent.
			altered, err := publication.StoreObjectContext(context.Background(), root, NativeRecordPrefix, raw)
			if err != nil {
				t.Fatal(err)
			}
			if altered.ID == parent.ID {
				t.Fatal("intent absent without changing identity")
			}
			if _, err := OpenNativeRecord(context.Background(), root, altered, NativeRetentionLimits{}, nil); err == nil || !strings.Contains(err.Error(), "unsupported "+field+" policy") {
				t.Fatalf("absent intent not explicitly refused: %v", err)
			}
		})
	}
	if _, err := OpenNativeRecord(context.Background(), root, parent, NativeRetentionLimits{}, nil); err != nil {
		t.Fatalf("original immutable parent changed: %v", err)
	}
}
