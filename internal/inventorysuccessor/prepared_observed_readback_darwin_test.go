//go:build darwin && lsp_trace_controlled_describe_fixture

package inventorysuccessor

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"time"

	"lsp-trace/internal/publication"
)

func TestPreparedObservedReadbackProcess(t *testing.T) {
	directory := os.Getenv("PREPARED_OBSERVED_ROOT")
	if directory == "" {
		t.Skip("fixture subprocess only")
	}
	var ref publication.StoredObject
	if err := json.Unmarshal([]byte(os.Getenv("PREPARED_OBSERVED_REF")), &ref); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	raw, err := publication.ReadObject(root, preparedDescribeHandoffNamespace, ref)
	if err != nil {
		t.Fatal(err)
	}
	var h preparedDescribeHandoff
	if err = json.Unmarshal(raw, &h); err != nil {
		t.Fatal(err)
	}
	work, err := root.OpenPrivateChild("first-folder-"+h.Run, false)
	if err != nil {
		t.Fatal(err)
	}
	defer work.Close()
	ctrl, err := work.OpenPrivateChild("folder-controller", false)
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	cutoff := h.TaskExpiry
	if untimedPreparedDescribe(h.Grant.Job) {
		cutoff, err = strconv.ParseInt(os.Getenv("PREPARED_OBSERVED_ISSUED_CUTOFF"), 10, 64)
		if err != nil || cutoff <= 0 {
			t.Fatal("missing issued cutoff", err)
		}
	}
	now := time.Now()
	phase := os.Getenv("PREPARED_OBSERVED_PHASE")
	if phase == "before" && now.UnixNano() >= cutoff || phase == "after" && now.UnixNano() <= cutoff {
		t.Fatalf("wrong timing: phase=%s now=%d persisted run cutoff=%d", phase, now.UnixNano(), cutoff)
	}
	got, err := (&kernelV2{root: ctrl}).reopen(context.Background(), h.Grant.Job, verificationLimitsV2{4096, 64 << 20, 16384})
	t.Logf("validated controller at=%s run cutoff=%s identity=%s disposition=%s charge=%v err=%v", now.Format(time.RFC3339Nano), time.Unix(0, cutoff).Format(time.RFC3339Nano), got.Identity, got.Disposition, got.Charged.vector(), err)
	if err != nil || got.Disposition != "OBSERVED" || got.Charged != h.Grant.Charge {
		t.Fatal("validated OBSERVED/exact charge readback failed")
	}
	t.Logf("VALIDATED_OBSERVED %s %v", got.Identity, got.Charged.vector())
}
