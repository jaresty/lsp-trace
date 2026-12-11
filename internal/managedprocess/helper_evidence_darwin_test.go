package managedprocess

import (
	"errors"
	"testing"
)

func TestDarwinCensusExplicitlyUnavailable(t *testing.T) {
	for _, observation := range []GroupCensusObservation{censusLocalDarwinGroup(23, 64), censusLocalDarwinGroupPrivateWindow(23, nil)} {
		if !observation.NotChecked || !errors.Is(observation.Err, errDarwinCensusUnavailable) || observation.ProcessGroupID != 23 || observation.Bounded {
			t.Fatalf("unavailable observation represented as evidence: %+v", observation)
		}
	}
}
