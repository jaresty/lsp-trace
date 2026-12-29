package census

import (
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	"path/filepath"
	"strings"
	"testing"
)

func captureCheck(t *testing.T, id string, predicate func() bool) {
	t.Helper()
	t.Run(id, func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("%s: FAIL missing observation (%v)", id, r)
			}
		}()
		if !predicate() {
			t.Fatalf("%s: FAIL", id)
		}
		t.Log(id + ": PASS")
	})
}

type captureWrongObject struct {
	Objects
	wrong sourceobject.Identity
}

func (s captureWrongObject) Publish([]byte) (sourceobject.Identity, error) { return s.wrong, nil }

func TestCaptureQualification(t *testing.T) {
	for _, phrase := range []string{"ANALYZED_VERSION_UNVERIFIED", "authority=0", "accepted=false", "completeness=UNKNOWN", "absence=PROHIBITED", "not native wire frames or authenticated custody", "Source-content verification DEFERRED", "Consumer readiness NOT_EVALUATED", "symbols, graph, numerical grouping, inventory and refactoring NOT_ADMITTED"} {
		t.Run("P5-"+phrase, func(t *testing.T) {
			if !strings.Contains(CaptureQualification, phrase) {
				t.Fatal("P5-qualification: required limitation missing:", phrase)
			}
		})
	}
	for _, role := range []string{"invocation", "state", "initialization", "params", "result"} {
		t.Run("fresh-global/"+role, func(t *testing.T) {
			d, path, m := capturePublished(t)
			if _, err := InspectCapture(context.Background(), path, d); err != nil {
				t.Fatal("fixture first inspect:", err)
			}
			raw, err := publication.ReadObjectExactContext(context.Background(), d.Artifacts, CaptureArtifactPrefix, *m.Evidence)
			if err != nil {
				t.Fatal(err)
			}
			var carrier CaptureCarrier
			if err := json.Unmarshal(raw, &carrier); err != nil {
				t.Fatal(err)
			}
			id := carrier.Invocation
			switch role {
			case "state":
				id = carrier.State
			case "initialization":
				id = carrier.Originals.Initialization
			case "params":
				id = carrier.Originals.Initialize.Params
			case "result":
				id = carrier.Originals.Initialize.Result
			}
			deny := &captureDenySource{Objects: d.Objects, denied: id}
			d.Objects = deny
			_, err = InspectCapture(context.Background(), path, d)
			captureCheck(t, "P4-fresh-rejection", func() bool { return err != nil })
			captureCheck(t, "P4-fresh-read", func() bool { return deny.reads > 0 })
		})
	}
	t.Run("wrong-global-identity", func(t *testing.T) {
		d := captureTestDeps(t)
		r := capturePartial(t, d)
		wrong, err := d.Objects.Publish([]byte("wrong object"))
		if err != nil {
			t.Fatal(err)
		}
		d.Objects = captureWrongObject{d.Objects, wrong}
		path := filepath.Join(t.TempDir(), "capture.json")
		m, err := CaptureIndependent(context.Background(), path, d, func(context.Context) (provider.CaptureResult, error) {
			return r, errors.New("controlled prelaunch failure")
		})
		captureCheck(t, "P2-global-retention-error", func() bool { return err != nil })
		captureCheck(t, "P2-global-retention-cause", func() bool { return errors.Is(err, ErrInvalid) })
		captureCheck(t, "P2-global-no-reference", func() bool { return m.Evidence == nil })
		captureCheck(t, "P4-global-failed", func() bool { return m.Status == "failed" })
	})
}
