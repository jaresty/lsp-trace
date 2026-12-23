package censuslineagepilot

import (
	"lsp-trace/internal/acquisition"
	"reflect"
	"testing"
)

func TestValidatedMetadataUsesAcquisitionResultOwner(t *testing.T) {
	original := struct{ Result acquisition.Result }{acquisition.Result{Targets: []acquisition.TargetResult{{Outgoing: acquisition.DirectionResult{Expansions: []acquisition.Expansion{{Methods: []acquisition.MethodOutcome{{Method: "observed"}}}}}}}}}
	v, err := cloneValidatedMetadataPrivateV2(reflect.ValueOf(original))
	if err != nil {
		t.Fatal(err)
	}
	copy := v.Interface().(struct{ Result acquisition.Result })
	if !reflect.DeepEqual(original, copy) {
		t.Fatal("result changed")
	}
	copy.Result.Targets[0].Outgoing.Expansions[0].Methods[0].Method = "changed"
	if original.Result.Targets[0].Outgoing.Expansions[0].Methods[0].Method != "observed" {
		t.Fatal("result not detached")
	}
	if _, err := cloneValidatedMetadataPrivateV2(reflect.ValueOf(struct{ private []string }{[]string{"not acquisition"}})); err == nil {
		t.Fatal("unrelated private metadata admitted")
	}
}
