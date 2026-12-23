package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
)

// Exercise admission only after standard publication and independent exact readback.
// The two fixtures distinguish a compatible absent policy from observations that
// the historical scheduler could not have produced. Neither authenticates a producer.
func assertStoredNativePolicyMutations(t *testing.T, root *publication.Root, raw []byte, opened graphprovenance.NativeOpened, absentDiffers bool) {
	t.Helper()
	// Root-policy compatibility is a historical-policy test. Publish and admit
	// an explicit historical control before changing root scheduling alone.
	if opened.Record.Intent.Request.CompletionPolicy != "" {
		raw = bytes.Replace(raw, []byte(`"completion_policy":"REQUEST_SCOPE_V1",`), nil, 1)
		stored, err := publication.StoreObjectContext(context.Background(), root, graphprovenance.NativeRecordPrefix, raw)
		if err != nil {
			t.Fatal(err)
		}
		opened, err = graphprovenance.OpenNativeRecord(context.Background(), root, stored, graphprovenance.NativeRetentionLimits{}, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	field := []byte(`"root_traversal_policy":"INDEPENDENT_ROOTS_V1",`)
	if bytes.Count(raw, field) != 1 || len(opened.Views.Targets) != 1 {
		t.Fatal("policy fixture shape changed")
	}
	target := opened.Views.Targets[0]
	historicalStarts := append(append(append([]string{}, target.Outgoing.FrontierIDs...), target.Outgoing.SuccessfulEmptyIDs...), target.Outgoing.IdentityOnlyTerminalIDs...)
	if len(target.Incoming.StartIDs) != 1 || target.Incoming.StartIDs[0] != target.Resolution.Identity.ID {
		t.Fatal("fixture lacks independent incoming root")
	}
	if absentDiffers {
		if len(historicalStarts) != 0 {
			t.Fatal("absent-policy rejection fixture no longer differs from historical starts")
		}
	} else if !reflect.DeepEqual(historicalStarts, target.Incoming.StartIDs) {
		t.Fatal("historical positive fixture no longer has equivalent starts")
	}
	protocols := map[sourceobject.Identity]bool{}
	incoming := 0
	for _, op := range opened.Record.Operations {
		if op.Protocol != nil {
			protocols[op.Protocol.Identity] = true
		}
		if op.Observation.Method == "callHierarchy/incomingCalls" && op.Observation.Attempted && op.Observation.Outcome == "SUCCESS" {
			incoming++
		}
	}
	if incoming != 1 || len(protocols) == 0 || opened.Record.Seed != nil {
		t.Fatal("fixture must retain one actual incoming observation and protocol objects without seed Gets")
	}
	// Alter only outer whitespace: reformatting nested RawMessage parameters
	// would change their deliberately exact replay bytes.
	control := append([]byte("\n"), raw...)
	absentError := ""
	if absentDiffers {
		absentError = "unconsumed observations or interruptions"
	}
	cases := []struct {
		name, replacement, wantError string
		numeric, replay              bool
	}{
		{name: "valid-outer-whitespace-control", replay: true},
		{name: "unknown", replacement: `"root_traversal_policy":"UNKNOWN",`, wantError: "unsupported root traversal policy"},
		{name: "null", replacement: `"root_traversal_policy":null,`, wantError: "intent: request: root_traversal_policy: null required native value"},
		{name: "empty", replacement: `"root_traversal_policy":"",`, wantError: "unsupported root traversal policy"},
		{name: "duplicate", replacement: string(field) + string(field), wantError: `duplicate JSON member "root_traversal_policy"`},
		{name: "case-field", replacement: `"Root_traversal_policy":"INDEPENDENT_ROOTS_V1",`, wantError: "intent: request: unknown native field Root_traversal_policy"},
		{name: "case-value", replacement: `"root_traversal_policy":"independent_roots_v1",`, wantError: "unsupported root traversal policy"},
		{name: "numeric-integer", replacement: `"root_traversal_policy":1,`, numeric: true},
		{name: "numeric-fraction", replacement: `"root_traversal_policy":1.5,`, numeric: true},
		{name: "absent", wantError: absentError, replay: true},
	}
	for _, tc := range cases {
		changed := bytes.Replace(raw, field, []byte(tc.replacement), 1)
		if tc.name == "valid-outer-whitespace-control" {
			changed = control
		}
		sum := sha256.Sum256(changed)
		expected := publication.StoredObject{ID: fmt.Sprintf("%x", sum), Bytes: len(changed)}
		stored, err := publication.StoreObjectContext(context.Background(), root, graphprovenance.NativeRecordPrefix, changed)
		if err != nil || stored != expected {
			t.Fatalf("%s immutable publication identity/length: got=%+v want=%+v err=%v", tc.name, stored, expected, err)
		}
		readback, err := publication.ReadObjectExactContext(context.Background(), root, graphprovenance.NativeRecordPrefix, stored)
		if err != nil || !bytes.Equal(readback, changed) {
			t.Fatalf("%s stored parent readback: %v", tc.name, err)
		}
		gets := map[sourceobject.Identity]int{}
		got, err := graphprovenance.OpenNativeRecord(context.Background(), root, stored, graphprovenance.NativeRetentionLimits{}, func(role graphprovenance.NativeObjectRole, id sourceobject.Identity) {
			if role != graphprovenance.NativeProtocol || !protocols[id] {
				t.Fatalf("%s unexpected Get role=%s identity=%+v", tc.name, role, id)
			}
			gets[id]++
		})
		var parentErr *graphprovenance.NativeParentError
		if errors.As(err, &parentErr) {
			t.Fatalf("%s failed at parent boundary, not policy/replay: %v", tc.name, err)
		}
		wantGets := 0
		if tc.replay {
			wantGets = len(protocols)
		}
		if len(gets) != wantGets {
			t.Fatalf("%s decoder/replay Get boundary: got=%d want=%d err=%v", tc.name, len(gets), wantGets, err)
		}
		for id, n := range gets {
			if n != 1 {
				t.Fatalf("%s duplicate protocol Get %v: %d", tc.name, id, n)
			}
		}
		if tc.numeric {
			var typeErr *json.UnmarshalTypeError
			if !errors.As(err, &typeErr) || typeErr.Type != reflect.TypeFor[string]() || typeErr.Value != "number" {
				t.Fatalf("%s expected numeric-to-policy string decode rejection, got %T: %v", tc.name, err, err)
			}
		} else if tc.wantError != "" {
			// These decoder/replay errors have no exported sentinel. Exact owner-owned
			// messages, typed parent exclusion and Get counts disambiguate the boundary.
			if err == nil || err.Error() != tc.wantError {
				t.Fatalf("%s expected policy/replay error %q, got %T: %v", tc.name, tc.wantError, err, err)
			}
		} else {
			if err != nil || !reflect.DeepEqual(got.Views, opened.Views) {
				t.Fatalf("%s valid persisted control changed replay: %v", tc.name, err)
			}
			wantPolicy := acquisition.IndependentRootsV1
			if tc.name == "absent" {
				wantPolicy = ""
			}
			if got.Record.Intent.Request.RootTraversalPolicy != wantPolicy {
				t.Fatalf("%s retained policy rewritten", tc.name)
			}
		}
		t.Logf("stored-policy case=%s absent-differs=%v exact-parent=%s bytes=%d protocol-gets=%d result=%v", tc.name, absentDiffers, stored.ID, stored.Bytes, len(gets), err)
	}
}
