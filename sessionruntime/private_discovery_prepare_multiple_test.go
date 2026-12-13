package sessionruntime

import "testing"

func TestPrepareMultipleSnapshotFallback(t *testing.T) {
	for _, tc := range []struct {
		name  string
		prior bool
		want  string
	}{{"multiple", false, "MULTIPLE"}, {"earlier_refusal", true, ""}} {
		t.Run(tc.name, func(t *testing.T) {
			w := new(privateDiscoveryWindow)
			if tc.prior {
				w.refusal = PrivateDiscoveryRefusal{Stage: PrivateDiscoveryRead}
			}
			w.snapshotConsume(ErrFolderPrepareMultiple)
			d, ok := PrivateDiscoveryRefusalFromError(w.refusalError(PrivateDiscoveryConsume, false))
			if !ok || d.Acquisition.PrepareReason != tc.want || tc.prior && d.Stage != PrivateDiscoveryRead {
				t.Fatalf("valid=%t stage=%v reason=%q", ok, d.Stage, d.Acquisition.PrepareReason)
			}
		})
	}
}
