package manageddiagnostic

import (
	"runtime"
	"testing"
	"unsafe"
)

func TestEventGo127EligibilityPure(t *testing.T) {
	for _, tc := range [][3]string{{"go1.26.5", "darwin", "arm64"}, {"go1.27.3", "darwin", "arm64"}, {"go1.27.5", "darwin", "arm64"}, {"go1.27.4", "linux", "amd64"}, {"go1.27.4", "darwin", "amd64"}} {
		if eventRepresentationSupportedFor(tc[0], tc[1], tc[2]) {
			t.Fatalf("unqualified event configuration admitted: %v", tc)
		}
	}
	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" && !EventRepresentationSupported() {
		t.Fatal("qualified event representation refused")
	}
}

func TestEventGo127LayoutPure(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		if EventRepresentationSupported() {
			t.Fatal("unqualified platform admitted")
		}
		return
	}
	if runtime.Version() != "go1.27.4" {
		t.Fatal("unqualified probe toolchain")
	}
	if unsafe.Sizeof(Event{}) != 40 || unsafe.Alignof(Event{}) != 8 || unsafe.Offsetof(Event{}.Sequence) != 0 || unsafe.Offsetof(Event{}.ElapsedNS) != 8 || unsafe.Offsetof(Event{}.Kind) != 16 || unsafe.Offsetof(Event{}.Code) != 18 || unsafe.Offsetof(Event{}.Count) != 24 || unsafe.Offsetof(Event{}.Flag) != 32 || unsafe.Sizeof(EventSnapshot{}) != 48 || unsafe.Alignof(EventSnapshot{}) != 8 || unsafe.Offsetof(EventSnapshot{}.Events) != 0 || unsafe.Offsetof(EventSnapshot{}.Omitted) != 24 || unsafe.Offsetof(EventSnapshot{}.Late) != 32 || unsafe.Offsetof(EventSnapshot{}.Closed) != 40 {
		t.Fatal("event/snapshot representation changed")
	}
	t.Logf("GO127_EVENT_LAYOUT exact 40/8 and 48/8 with unchanged offsets; admitted=%t", EventRepresentationSupported())
}
