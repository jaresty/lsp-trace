package sessionruntime

import (
	"errors"
	"testing"
)

func TestFolderSelectedStopSnapshot(t *testing.T) {
	var w privateDiscoveryWindow
	cause := errors.New("selection refused")
	err := FolderSelectedAcquisitionFailed.Wrap(cause)
	if !errors.Is(err, cause) || err.Error() != cause.Error() {
		t.Fatal("lost selected error")
	}
	w.snapshotConsume(err)
	if w.acquisition.FolderStop != FolderSelectedAcquisitionFailed {
		t.Fatal("lost selected stop")
	}
	w.snapshotConsume(FolderSelectedAcquisitionFailed.Wrap(nil))
	if w.acquisition.Outcome != "succeeded" || w.acquisition.FolderStop != "" {
		t.Fatal("invented or stale stop")
	}
	if FolderStopCondition("untrusted").Wrap(cause) != cause {
		t.Fatal("accepted unknown label")
	}
}
