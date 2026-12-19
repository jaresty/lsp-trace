package captureset

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"
	"testing/iotest"

	"lsp-trace/internal/publication"
)

type countCloseV2 struct {
	io.ReadCloser
	close func()
}

func (r *countCloseV2) Close() error { r.close(); return r.ReadCloser.Close() }

type writeFuncV2 func([]byte) (int, error)

func (w writeFuncV2) Write(p []byte) (int, error) { return w(p) }

type closeErrorV2 struct {
	io.Reader
	err error
}

func (r closeErrorV2) Close() error { return r.err }

func TestV2Independent64TargetBatch(t *testing.T) {
	m, raw := v2Fixture(t, 64, 64, "unavailable")
	if m.Batches[0].TargetCount != 64 {
		t.Fatal("fixture batch changed")
	}
	if _, err := VerifyEvidenceV2(m, raw); err != nil {
		t.Fatal("upstream-valid 64-target batch refused by scheduling window", err)
	}
}

func TestV2FormerTargetLimit(t *testing.T) {
	m, raw := v2Fixture(t, 10001, 64, "unavailable")
	if _, err := VerifyEvidenceV2(m, raw); err != nil {
		t.Fatal("valid 10001-target mixed evidence refused", err)
	}
	t.Logf("VALID_TARGETS=%d VALID_CARRIERS=%d", len(m.Targets), len(raw))
}

func TestV2StreamingTinyIO(t *testing.T) {
	m, raw := v2Fixture(t, 3, 2, "mixed")
	source, err := sourceBytesV2(m, raw)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	maxWrite := 0
	writer := writeFuncV2(func(p []byte) (int, error) {
		if len(p) > maxWrite {
			maxWrite = len(p)
		}
		// A normal Writer whose underlying transport performs tiny writes.
		for _, b := range p {
			if err := out.WriteByte(b); err != nil {
				return 0, err
			}
		}
		return len(p), nil
	})
	n, digest, err := WriteBundleV2(context.Background(), writer, m, source)
	if err != nil || n != uint64(out.Len()) || digest != rawDigest(out.Bytes()) || maxWrite > transferBytesV2 {
		t.Fatal("stream framing/digest/transfer mismatch", err, maxWrite)
	}
	visits := 0
	got, report, err := WalkBundleV2(context.Background(), iotest.OneByteReader(bytes.NewReader(out.Bytes())), func(c ConstituentV2, b []byte) error {
		if !bytes.Equal(b, raw[visits]) || c != m.Constituents[visits] {
			t.Fatal("tiny I/O lost exact bytes")
		}
		visits++
		return nil
	})
	if err != nil || got.LogicalDigest != m.LogicalDigest || !report.OrderedSeedCarrierJoinsVerified || visits != len(raw) {
		t.Fatal("tiny stream roundtrip", err)
	}
	t.Logf("STREAM_BYTES=%d MAX_WRITE=%d", n, maxWrite)
}

func TestV2IntrinsicArithmeticAndTruncation(t *testing.T) {
	m, raw := v2Fixture(t, 1, 1, "unavailable")
	m.Constituents[0].ByteLength = math.MaxInt
	m = resignV2(m)
	if _, err := EncodeBundleV2(m, raw); !errors.Is(err, ErrOverflowV2) {
		t.Fatal("unrepresentable materialized slice length admitted", err)
	}
	if _, err := checkedAddV2(math.MaxUint64, 1); !errors.Is(err, ErrOverflowV2) {
		t.Fatal("addition overflow admitted")
	}
	if n, err := checkedAddV2(math.MaxUint64-1, 1); err != nil || n != math.MaxUint64 {
		t.Fatal("representable boundary refused", err)
	}
	// Mathematical framing witness only: no claim of materializing or publishing
	// these bytes. It proves the arithmetic has no former 64-MiB veto.
	n, err := bundleSizeV2(ManifestV2{PlanV2: PlanV2{Constituents: []ConstituentV2{{ByteLength: 1}}}}, 64<<20)
	if err != nil || n <= 64<<20 {
		t.Fatal("representable aggregate over 64MiB refused", n, err)
	}
	if _, err := bundleSizeV2(ManifestV2{PlanV2: PlanV2{Constituents: []ConstituentV2{{ByteLength: math.MaxInt}, {ByteLength: math.MaxInt}, {ByteLength: math.MaxInt}}}}, math.MaxUint64); !errors.Is(err, ErrOverflowV2) {
		t.Fatal("framing overflow admitted")
	}
	b := make([]byte, 16)
	copy(b, bundleMagicV2)
	binary.BigEndian.PutUint64(b[8:], math.MaxUint64)
	if _, _, err := WalkBundleV2(context.Background(), bytes.NewReader(b), nil); !errors.Is(err, ErrOverflowV2) {
		t.Fatal("unrepresentable declared extent admitted", err)
	}
	// Large declared length with one actual byte must fail on EOF, not allocate
	// the declared extent or classify a total-size policy refusal.
	binary.BigEndian.PutUint64(b[8:], uint64(math.MaxInt))
	b = append(b, '{')
	if _, _, err := WalkBundleV2(context.Background(), bytes.NewReader(b), nil); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal("truncated extent not handled incrementally", err)
	}
}

func TestV2StreamCancellationAndIOFailures(t *testing.T) {
	m, raw := v2Fixture(t, 1, 1, "empty")
	source, _ := sourceBytesV2(m, raw)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := WriteBundleV2(ctx, io.Discard, m, source); !errors.Is(err, context.Canceled) {
		t.Fatal("initial cancellation lost", err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	writer := writeFuncV2(func(b []byte) (int, error) { cancel(); return len(b), nil })
	if _, _, err := WriteBundleV2(ctx, writer, m, source); !errors.Is(err, context.Canceled) {
		t.Fatal("midstream cancellation lost", err)
	}
	if _, _, err := WriteBundleV2(context.Background(), writeFuncV2(func([]byte) (int, error) { return 0, nil }), m, source); !errors.Is(err, io.ErrShortWrite) {
		t.Fatal("zero-progress writer admitted", err)
	}
	fault := errors.New("controlled I/O failure")
	if _, _, err := WriteBundleV2(context.Background(), writeFuncV2(func([]byte) (int, error) { return 0, fault }), m, source); !errors.Is(err, fault) {
		t.Fatal("real writer error lost", err)
	}
	if _, _, err := WriteBundleV2(context.Background(), io.Discard, m, func(c ConstituentV2) (io.ReadCloser, error) { return closeErrorV2{bytes.NewReader(raw[0]), fault}, nil }); !errors.Is(err, fault) {
		t.Fatal("source close error lost", err)
	}
	encoded, err := EncodeBundleV2(m, raw)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	if _, _, err = WalkBundleV2(ctx, bytes.NewReader(encoded), func(ConstituentV2, []byte) error { cancel(); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal("visitor cancellation lost", err)
	}
	encoded[len(encoded)-2] ^= 1
	if _, _, err = WalkBundleV2(context.Background(), iotest.OneByteReader(bytes.NewReader(encoded)), nil); err == nil {
		t.Fatal("stream tamper admitted")
	}
}

func TestV2PagedTamperAndStagingCancellation(t *testing.T) {
	m, raw := v2Fixture(t, 2, 1, "mixed")
	for _, mode := range []string{"page-tamper", "missing-page", "invented-count", "staging-cancel"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			root, err := publication.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			p := NewPublisherV2WithTrace(root, func(e publication.BoundFileTraceEvent) {
				if mode == "staging-cancel" && e.Stage == "PAGE" {
					cancel()
				}
			})
			result := p.Publish(ctx, m, raw)
			if mode == "staging-cancel" {
				if !errors.Is(result.Err, context.Canceled) || result.Committed || result.Receipt != nil || result.StagedPages != 1 {
					t.Fatalf("staging cancellation: %+v", result)
				}
				if _, err := os.Stat(filepath.Join(root.Path(), CaptureSetPublicationSelectorV2(m))); !os.IsNotExist(err) {
					t.Fatal("staging committed root", err)
				}
				return
			}
			if result.Err != nil {
				t.Fatal(result.Err)
			}
			indexRaw, err := publication.ReadVerifiedBoundFile(root, result.Receipt.FinalSelector, indexByteExtentV2())
			if err != nil {
				t.Fatal(err)
			}
			index, err := parseIndexV2(indexRaw)
			if err != nil {
				t.Fatal(err)
			}
			pagePath := filepath.Join(root.Path(), pageSelectorV2(index.LastPage))
			switch mode {
			case "page-tamper":
				if err = os.WriteFile(pagePath, []byte("tampered"), 0600); err != nil {
					t.Fatal(err)
				}
			case "missing-page":
				if err = os.Remove(pagePath); err != nil {
					t.Fatal(err)
				}
			case "invented-count":
				index.BundleByteLength = math.MaxUint64
				index.PageCount = (index.BundleByteLength-1)/transferBytesV2 + 1
				if err = os.WriteFile(filepath.Join(root.Path(), result.Receipt.FinalSelector), indexBytesV2(index), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, _, err = p.Verify(context.Background(), result.Receipt.FinalSelector); err == nil {
				t.Fatal("altered page graph admitted")
			}
			if _, err = p.ResolveConstituent(context.Background(), result.Receipt.FinalSelector, m.Constituents[0].ImmutableSelector); err == nil {
				t.Fatal("altered page graph resolved evidence")
			}
		})
	}
}
