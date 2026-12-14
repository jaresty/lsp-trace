package sessionruntime

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestSelectedCheckSnapshot(t *testing.T) {
	cause := errors.New("private test marker")
	var w privateDiscoveryWindow
	for _, check := range []FolderSelectedCheck{FolderTargetCount, FolderRequestBuild, FolderFrozenDeclaration, FolderFrozenBinding, FolderSessionBinding, FolderMixedAcquisition} {
		t.Run(string(check), func(t *testing.T) {
			err := FolderSelectedAcquisitionFailed.Wrap(check.Wrap(cause))
			if !errors.Is(err, cause) || err.Error() != cause.Error() {
				t.Fatal("error identity changed")
			}
			w.snapshotConsume(err)
			raw, e := json.Marshal(w.acquisition)
			if e != nil || w.acquisition.SelectedCheck != check || w.acquisition.FolderStop != FolderSelectedAcquisitionFailed || !bytes.Contains(raw, []byte(`"selected_check":"`+string(check)+`"`)) || bytes.Contains(raw, []byte(cause.Error())) {
				t.Fatal("wrong diagnostic", string(raw), e)
			}
			w.snapshotConsume(FolderDiscoveryIncomplete.Wrap(check.Wrap(cause)))
			if w.acquisition.SelectedCheck != "" {
				t.Fatal("selected check on discovery refusal")
			}
			w.snapshotConsume(FolderSelectedAcquisitionFailed.Wrap(check.Wrap(nil)))
			if w.acquisition.SelectedCheck != "" || w.acquisition.Outcome != "succeeded" {
				t.Fatal("stale check on success")
			}
		})
	}
	if FolderSelectedCheck("private test marker").Wrap(cause) != cause {
		t.Fatal("unknown check accepted")
	}
}
