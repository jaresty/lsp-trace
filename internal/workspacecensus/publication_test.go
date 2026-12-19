package workspacecensus

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"lsp-trace/internal/captureset"
	ca "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/publication"
)

func mint(t *testing.T, p ca.WorkspaceProjection) *Assembly {
	t.Helper()
	a, err := NewAssembly(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}
func openRoot(t *testing.T) *publication.Root {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	r, err := publication.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}
func requireFailure(t *testing.T, o Outcome, code string, committed bool, selector string) {
	t.Helper()
	if o.Result != nil || o.Diagnostic == nil || o.Diagnostic.Code != code || o.Diagnostic.Committed != committed || o.Diagnostic.Retry || o.Diagnostic.Selector != selector || o.Diagnostic.SchemaVersion != DiagnosticVersion {
		t.Fatalf("wrong failure: result=%+v diagnostic=%+v; want code=%s committed=%t selector=%q", o.Result, o.Diagnostic, code, committed, selector)
	}
}

type probePublisher struct {
	Publisher
	mode     string
	cancel   context.CancelFunc
	calls    atomic.Int64
	resolves int
}

func (p *probePublisher) Publish(ctx context.Context, m captureset.ManifestV2, raw [][]byte) captureset.PublicationResultV2 {
	p.calls.Add(1)
	if p.mode == "precommit" {
		return captureset.PublicationResultV2{Code: "STAGING_FAILED", Err: errors.New("controlled precommit")}
	}
	if p.mode == "unclassified" {
		return captureset.PublicationResultV2{Err: errors.New("controlled failure")}
	}
	r := p.Publisher.Publish(ctx, m, raw)
	switch p.mode {
	case "cancel-after":
		p.cancel()
	case "committed-storage":
		r.Code = "COMMITTED_STORAGE_FAILED"
		r.Err = errors.New("controlled close failure")
	case "receipt":
		r.Receipt.CloseStatus = "FAILED"
	case "bundle":
		r.BundleSHA256 = "invalid"
	}
	return r
}
func (p *probePublisher) Verify(ctx context.Context, s string) (captureset.ManifestV2, captureset.VerificationV2, error) {
	m, v, err := p.Publisher.Verify(ctx, s)
	switch p.mode {
	case "verify":
		return m, v, errors.New("controlled verify failure")
	case "proof":
		v.OrderedSeedCarrierJoinsVerified = false
	case "manifest":
		// A different but internally valid manifest must still be rejected.
		plan := m.PlanV2
		plan.CensusPolicy += "-substituted"
		m, err = captureset.PrepareV2(plan)
	}
	return m, v, err
}
func (p *probePublisher) ResolveConstituent(ctx context.Context, s, c string) ([]byte, error) {
	p.resolves++
	raw, err := p.Publisher.ResolveConstituent(ctx, s, c)
	if p.resolves == 2 {
		switch p.mode {
		case "readback":
			return []byte("substituted"), nil
		case "read-error":
			return nil, errors.New("controlled read error")
		case "cancel-readback":
			p.cancel()
		}
	}
	return raw, err
}

func TestBorrowedRootSuccessAndDuplicate(t *testing.T) {
	p := projectionFixture(t)
	a := mint(t, p)
	root := openRoot(t)
	o := Publish(context.Background(), a, root)
	if o.Result == nil || ValidateResult(*o.Result) != nil {
		t.Fatalf("publish: %+v", o.Diagnostic)
	}
	if err := root.ValidatePrivate(); err != nil {
		t.Fatalf("borrowed root closed: %v", err)
	}
	pub := captureset.NewPublisherV2(root)
	if _, _, err := pub.Verify(context.Background(), o.Result.Publication.FinalSelector); err != nil {
		t.Fatal(err)
	}
	requireFailure(t, Publish(context.Background(), a, root), "CAPABILITY_REPLAY", false, "")
	copied := *a
	requireFailure(t, Publish(context.Background(), &copied, root), "CAPABILITY_REPLAY", false, "")
	duplicate := Publish(context.Background(), mint(t, p), root)
	if duplicate.Result != nil || duplicate.Diagnostic == nil || duplicate.Diagnostic.Retry {
		t.Fatalf("duplicate admitted: %+v", duplicate)
	}
	if err := root.ValidatePrivate(); err != nil {
		t.Fatal("duplicate closed root", err)
	}
	if _, _, err := pub.Verify(context.Background(), o.Result.Publication.FinalSelector); err != nil {
		t.Fatal("duplicate harmed original", err)
	}
}

func TestBorrowedRootFailuresAndConsumption(t *testing.T) {
	p := projectionFixture(t)
	for _, mode := range []string{"precommit", "unclassified", "verify", "proof", "manifest", "readback", "read-error", "receipt", "bundle", "committed-storage", "cancel-after", "cancel-readback"} {
		t.Run(mode, func(t *testing.T) {
			root := openRoot(t)
			a := mint(t, p)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			pub := &probePublisher{Publisher: captureset.NewPublisherV2(root), mode: mode, cancel: cancel}
			o := PublishWithPublisher(ctx, a, pub)
			committed := mode != "precommit" && mode != "unclassified"
			selector := ""
			if committed {
				selector = captureset.CaptureSetPublicationSelectorV2(p.Manifest)
			}
			code := "COMMITTED_VERIFICATION_FAILED"
			switch mode {
			case "precommit":
				code = "STAGING_FAILED"
			case "unclassified":
				code = "PUBLICATION_FAILED"
			case "bundle":
				code = "COMMITTED_RESULT_INVALID"
			case "committed-storage":
				code = "COMMITTED_STORAGE_FAILED"
			case "cancel-after", "cancel-readback":
				code = "COMMITTED_CANCELLED"
			}
			requireFailure(t, o, code, committed, selector)
			if mode == "manifest" && pub.resolves != 0 {
				t.Fatal("substituted manifest reached readback")
			}
			requireFailure(t, Publish(context.Background(), a, root), "CAPABILITY_REPLAY", false, "")
			if err := root.ValidatePrivate(); err != nil {
				t.Fatalf("failure closed borrowed root: %v", err)
			}
			if committed {
				if _, _, err := captureset.NewPublisherV2(root).Verify(context.Background(), selector); err != nil {
					t.Fatal("committed object unreadable", err)
				}
			} else if next := Publish(context.Background(), mint(t, p), root); next.Result == nil {
				t.Fatal("root not reusable", next.Diagnostic)
			}
		})
	}
}

func TestAssemblyGuards(t *testing.T) {
	p := projectionFixture(t)
	a := mint(t, p)
	p.ManifestBytes[0] = '!'
	p.Constituents[0].Raw[0] = '!'
	p.Batches[0].CanonicalSeedsV2[0] = '!'
	if _, err := NewAssembly(p); err == nil {
		t.Fatal("corrupt retained projection admitted")
	}
	if o := Publish(context.Background(), a, openRoot(t)); o.Result == nil {
		t.Fatal("caller alias corrupted snapshot", o.Diagnostic)
	}
	p = projectionFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a = mint(t, p)
	pub := &probePublisher{}
	requireFailure(t, PublishWithPublisher(ctx, a, pub), "CANCELLED", false, "")
	requireFailure(t, PublishWithPublisher(context.Background(), a, pub), "CAPABILITY_REPLAY", false, "")
	if pub.calls.Load() != 0 {
		t.Fatal("cancel reached publisher")
	}
	a = mint(t, p)
	a.state.snapshot = func() (ca.WorkspaceProjection, error) {
		return ca.WorkspaceProjection{}, errors.New("corrupt private snapshot")
	}
	requireFailure(t, PublishWithPublisher(context.Background(), a, pub), "ASSEMBLY_INVALID", false, "")
	requireFailure(t, PublishWithPublisher(context.Background(), a, pub), "CAPABILITY_REPLAY", false, "")
	requireFailure(t, PublishWithPublisher(context.Background(), &Assembly{}, pub), "CAPABILITY_REPLAY", false, "")
	requireFailure(t, PublishWithPublisher(context.Background(), nil, pub), "INVALID_CAPABILITY", false, "")
	requireFailure(t, PublishWithPublisher(nil, mint(t, p), pub), "INVALID_CAPABILITY", false, "")
	a = mint(t, p)
	requireFailure(t, PublishWithPublisher(context.Background(), a, nil), "INVALID_PUBLISHER", false, "")
	requireFailure(t, PublishWithPublisher(context.Background(), a, pub), "CAPABILITY_REPLAY", false, "")
	a = mint(t, p)
	requireFailure(t, Publish(context.Background(), a, nil), "INVALID_INPUT", false, "")
	requireFailure(t, Publish(context.Background(), a, nil), "CAPABILITY_REPLAY", false, "")
}

func TestAssemblyConcurrentOneShot(t *testing.T) {
	p := projectionFixture(t)
	a := mint(t, p)
	root := openRoot(t)
	pub := &probePublisher{Publisher: captureset.NewPublisherV2(root)}
	const n = 8
	outcomes := make(chan Outcome, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; outcomes <- PublishWithPublisher(context.Background(), a, pub) }()
	}
	close(start)
	wg.Wait()
	close(outcomes)
	successes := 0
	for o := range outcomes {
		if o.Result != nil {
			successes++
		} else {
			requireFailure(t, o, "CAPABILITY_REPLAY", false, "")
		}
	}
	if successes != 1 || pub.calls.Load() != 1 {
		t.Fatalf("one shot violated: successes=%d publishes=%d", successes, pub.calls.Load())
	}
	if err := root.ValidatePrivate(); err != nil {
		t.Fatal(err)
	}
}

func TestWireParityAndResultGuards(t *testing.T) {
	p := projectionFixture(t)
	o := Publish(context.Background(), mint(t, p), openRoot(t))
	if o.Result == nil {
		t.Fatal(o.Diagnostic)
	}
	r := *o.Result
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	manifest, _ := json.Marshal(r.Manifest)
	receipt := r.Publication
	wantReceipt := fmt.Sprintf(`{"selector":%q,"root_sha256":%q,"root_byte_length":%d,"mechanism":%q,"namespace_atomic":%t,"crash_durability":%q,"directory_sync_status":%q,"close_status":%q,"verification_status":%q}`, receipt.FinalSelector, receipt.Digest, receipt.ByteLength, receipt.Mechanism, receipt.NamespaceAtomic, receipt.CrashDurability, receipt.DirectorySyncStatus, receipt.CloseStatus, receipt.VerificationStatus)
	want := fmt.Sprintf(`{"schema_version":"lsp-trace.workspace-census-result.v1","status":"PUBLISHED","completion":"BATCH_ACCOUNTING_COMPLETE_NOT_FACET_COMPLETENESS","census_id":%q,"manifest":%s,"publication":%s,"bundle_sha256":%q,"bundle_byte_length":%d}`, r.CensusID, manifest, wantReceipt, r.BundleSHA256, r.BundleByteLength)
	if string(raw) != want {
		t.Fatalf("wire drift:\n%s\n%s", raw, want)
	}
	for _, committed := range []bool{false, true} {
		selector := ""
		want := `{"schema_version":"lsp-trace.workspace-census-diagnostic.v1","code":"FAILED","committed":false,"retry":false}`
		if committed {
			selector = "fixed-selector"
			want = `{"schema_version":"lsp-trace.workspace-census-diagnostic.v1","code":"FAILED","committed":true,"retry":false,"selector":"fixed-selector"}`
		}
		raw, err := json.Marshal(Failure("FAILED", committed, selector).Diagnostic)
		if err != nil || string(raw) != want {
			t.Fatalf("diagnostic wire drift: %s / %v", raw, err)
		}
	}
	for name, mut := range map[string]func(*Result){
		"schema": func(r *Result) { r.SchemaVersion = "private" }, "status": func(r *Result) { r.Status = "SUCCEEDED" }, "completion": func(r *Result) { r.Completion = "COMPLETE" }, "census": func(r *Result) { r.CensusID = "" }, "bundle-length": func(r *Result) { r.BundleByteLength = 0 }, "bundle-digest": func(r *Result) { r.BundleSHA256 = "sha256:" + strings.Repeat("A", 64) }, "manifest-version": func(r *Result) { r.Manifest.SchemaVersion = captureset.Version }, "authority": func(r *Result) { r.Manifest.Authority = 1 }, "selector": func(r *Result) { r.Publication.FinalSelector = "wrong" }, "verified": func(r *Result) { r.Publication.VerificationStatus = "UNKNOWN" }, "atomic": func(r *Result) { r.Publication.NamespaceAtomic = false }, "sync": func(r *Result) { r.Publication.DirectorySyncStatus = "FAILED" }, "file-close": func(r *Result) { r.Publication.CloseStatus = "FAILED" }, "root-length": func(r *Result) { r.Publication.ByteLength = 0 }, "root-digest": func(r *Result) { r.Publication.Digest = "sha256:" + strings.Repeat("g", 64) },
	} {
		t.Run(name, func(t *testing.T) {
			copy := r
			mut(&copy)
			if ValidateResult(copy) == nil {
				t.Fatal("invalid result accepted")
			}
		})
	}
	if !bytes.Contains(raw, []byte(`"authority":0`)) {
		t.Fatal("authority ceiling changed")
	}
}
