package provider

import (
	"context"
	"testing"
)

func TestSourceAccountingNotAdmission(t *testing.T) {
	for _, deep := range []bool{false, true} {
		t.Run(map[bool]string{false: "capture", true: "depth"}[deep], func(t *testing.T) {
			client, scope := fixture(t, &peer{})
			scope.Traversal.MaxEntries = 1
			scope.Traversal.MaxWork = 1
			scope.Traversal.MaxDepth = 1
			scope.Limits.MaxResponseBytes = 1
			scope.Limits.MaxEvidenceBytes = 1
			if deep {
				scope.DownDepth = 65
				scope.UpDepth = 65
			}
			got, err := Acquire(context.Background(), client, scope)
			if err != nil {
				t.Fatal(err)
			}
			r, err := got.Record()
			if err != nil {
				t.Fatal(err)
			}
			if err = r.Validate(); err != nil {
				t.Fatal(err)
			}
			if len(got.Execution.Targets) == 0 {
				t.Fatal("lost source targets")
			}
		})
	}
}
