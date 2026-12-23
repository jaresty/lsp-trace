package inventorytracediag

import (
	"strings"
	"testing"
)

// Closed registry compatibility remains even though the old assembly is retired.
var phase14Names = []string{
	"PROJECTION_REFUSED", "COMPOSITE_BINDING_BOUND_REFUSED", "COMPOSITE_BINDING_JSON_REFUSED",
	"NATIVE_PREDECESSOR_COUNT_REFUSED", "NATIVE_PREDECESSOR_BYTES_REFUSED", "NATIVE_AGGREGATE_BOUND_REFUSED",
}

func TestPhase14RegistryDisabled(t *testing.T) {
	disabled(t)
	for _, want := range phase14Names {
		t.Run(want, func(t *testing.T) {
			index := -1
			for i, name := range codeNames {
				if name == want {
					if index >= 0 {
						t.Fatalf("ASSEMBLY_REGISTRY_%s duplicate", want)
					}
					index = i
				}
			}
			if index < 0 || !Valid(Code(index)) {
				t.Fatalf("ASSEMBLY_REGISTRY_%s missing", want)
			}
			if strings.Trim(want, "ABCDEFGHIJKLMNOPQRSTUVWXYZ_") != "" {
				t.Fatalf("ASSEMBLY_REGISTRY_%s nonstatic", want)
			}
			if n := testing.AllocsPerRun(100, func() { Event(nil, Code(index)); Begin(nil, Code(index)).End() }); n != 0 || Enabled() {
				t.Fatalf("ASSEMBLY_DISABLED_%s allocations=%v enabled=%v", want, n, Enabled())
			}
			t.Logf("ASSEMBLY_REGISTRY_%s PASS disabled-noop", want)
		})
	}
}
