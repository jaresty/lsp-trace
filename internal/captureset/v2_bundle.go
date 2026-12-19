package captureset

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"

	"lsp-trace/internal/graphprovenance"
)

const bundleMagicV2 = "LSPCSB02"

// Transfer granularity only. Repeating chunks never vetoes a larger object.
const transferBytesV2 = 32 << 10

var ErrOverflowV2 = errors.New("V2 length arithmetic overflow")

// BundleV2 is the materializing convenience result. Streaming users should use
// WalkBundleV2: it retains metadata and only one legacy carrier at a time.
type BundleV2 struct {
	Manifest     ManifestV2
	ManifestRaw  []byte
	Constituents [][]byte
	Verification VerificationV2
}

// ConstituentSourceV2 supplies data, never admission authority. The returned
// bytes must pass the same closed semantic and exact-identity checks.
type ConstituentSourceV2 func(ConstituentV2) (io.ReadCloser, error)

func checkedAddV2(a, b uint64) (uint64, error) {
	if b > math.MaxUint64-a {
		return 0, ErrOverflowV2
	}
	return a + b, nil
}
func bundleSizeV2(m ManifestV2, manifestBytes uint64) (uint64, error) {
	total, err := checkedAddV2(uint64(len(bundleMagicV2)+8), manifestBytes)
	if err != nil {
		return 0, err
	}
	for _, c := range m.Constituents {
		if c.ByteLength < 1 {
			return 0, errors.New("V2 positive constituent length required")
		}
		total, err = checkedAddV2(total, 8)
		if err != nil {
			return 0, err
		}
		total, err = checkedAddV2(total, uint64(c.ByteLength))
		if err != nil {
			return 0, err
		}
	}
	return total, nil
}

type contextReaderV2 struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReaderV2) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) > transferBytesV2 {
		p = p[:transferBytesV2]
	}
	n, err := r.r.Read(p)
	if n < 0 || n > len(p) {
		return 0, errors.New("invalid reader count")
	}
	if n == 0 && err == nil && len(p) > 0 {
		return 0, io.ErrNoProgress
	}
	return n, err
}
func writeAllV2(ctx context.Context, w io.Writer, p []byte) error {
	for len(p) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		q := p
		if len(q) > transferBytesV2 {
			q = q[:transferBytesV2]
		}
		n, err := w.Write(q)
		if n < 0 || n > len(q) {
			return errors.New("invalid writer count")
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		p = p[n:]
	}
	return ctx.Err()
}

// Never allocate a declared length. Grow only from actual bytes received, with
// bounded reads and cancellation; reject lengths the returned Go slice cannot
// represent. Carrier records also retain the unchanged upstream envelope bound.
func readRecordV2(ctx context.Context, r io.Reader, n uint64) ([]byte, error) {
	if n > uint64(math.MaxInt) {
		return nil, ErrOverflowV2
	}
	limited := &io.LimitedReader{R: contextReaderV2{ctx, r}, N: int64(n)}
	var out bytes.Buffer
	scratch := make([]byte, transferBytesV2)
	for limited.N > 0 {
		count, err := limited.Read(scratch)
		if count > 0 {
			_, _ = out.Write(scratch[:count])
		}
		if limited.N == 0 && (err == nil || err == io.EOF) {
			break
		}
		if err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
func sourceBytesV2(m ManifestV2, exact [][]byte) (ConstituentSourceV2, error) {
	if len(exact) != len(m.Constituents) {
		return nil, errors.New("V2 constituent cardinality mismatch")
	}
	by := make(map[string][]byte, len(exact))
	for _, raw := range exact {
		d := rawDigest(raw)
		if _, exists := by[d]; exists {
			return nil, errors.New("duplicate V2 carrier")
		}
		by[d] = raw
	}
	return func(c ConstituentV2) (io.ReadCloser, error) {
		raw, ok := by[c.SHA256]
		if !ok {
			return nil, errors.New("V2 missing carrier")
		}
		return io.NopCloser(bytes.NewReader(raw)), nil
	}, nil
}

// WriteBundleV2 streams exact canonical framing. A source is opened once per
// carrier and closed on every path; no aggregate carrier slice is retained.
// Output is tentative until success: an I/O/semantic failure can leave a prefix.
func WriteBundleV2(ctx context.Context, w io.Writer, m ManifestV2, source ConstituentSourceV2) (uint64, string, error) {
	if ctx == nil || w == nil || source == nil {
		return 0, "", errors.New("V2 context, writer and source required")
	}
	if err := ctx.Err(); err != nil {
		return 0, "", err
	}
	manifest, err := EncodeCanonicalV2(m)
	if err != nil {
		return 0, "", err
	}
	total, err := bundleSizeV2(m, uint64(len(manifest)))
	if err != nil {
		return 0, "", err
	}
	h := sha256.New()
	out := io.MultiWriter(w, h)
	emit := func(raw []byte) error { return writeAllV2(ctx, out, raw) }
	length := func(n uint64) error { var b [8]byte; binary.BigEndian.PutUint64(b[:], n); return emit(b[:]) }
	if err = emit([]byte(bundleMagicV2)); err != nil {
		return 0, "", err
	}
	if err = length(uint64(len(manifest))); err != nil {
		return 0, "", err
	}
	if err = emit(manifest); err != nil {
		return 0, "", err
	}
	batches := batchIndicesV2(m)
	for i, c := range m.Constituents {
		if err = ctx.Err(); err != nil {
			return 0, "", err
		}
		// This is inherited carrier validation, not a V2 container-size policy.
		if c.ByteLength > graphprovenance.MaxEnvelopeBytesV2+graphprovenance.MaxDiagnosticBytes {
			return 0, "", errors.New("inherited V3 envelope byte limit")
		}
		r, e := source(c)
		if e != nil {
			return 0, "", e
		}
		if r == nil {
			return 0, "", errors.New("nil V2 source")
		}
		raw, e := readRecordV2(ctx, r, uint64(c.ByteLength))
		if e == nil {
			var extra [1]byte
			_, e = io.ReadFull(contextReaderV2{ctx, r}, extra[:])
			if e == io.EOF {
				e = nil
			} else if e == nil {
				e = errors.New("trailing V2 source bytes")
			}
		}
		e = errors.Join(e, r.Close())
		if e != nil {
			return 0, "", e
		}
		if e = verifyCarrierV2(m, m.Batches[batches[i]], c, raw); e != nil {
			return 0, "", e
		}
		if err = length(uint64(len(raw))); err != nil {
			return 0, "", err
		}
		if err = emit(raw); err != nil {
			return 0, "", err
		}
	}
	return total, fmt.Sprintf("sha256:%x", h.Sum(nil)), ctx.Err()
}

// WalkBundleV2 validates the complete stream and visits one admitted carrier at
// a time. Visits are provisional until the function succeeds (later records can
// fail). Metadata is materialized; carrier data is not retained by this API.
func WalkBundleV2(ctx context.Context, r io.Reader, visit func(ConstituentV2, []byte) error) (ManifestV2, VerificationV2, error) {
	empty := ManifestV2{}
	report := VerificationV2{}
	if ctx == nil || r == nil {
		return empty, report, errors.New("V2 context and reader required")
	}
	in := contextReaderV2{ctx, r}
	magic := make([]byte, len(bundleMagicV2))
	if _, err := io.ReadFull(in, magic); err != nil {
		return empty, report, err
	}
	if string(magic) != bundleMagicV2 {
		return empty, report, errors.New("invalid V2 bundle magic")
	}
	var n uint64
	if err := binary.Read(in, binary.BigEndian, &n); err != nil {
		return empty, report, err
	}
	manifest, err := readRecordV2(ctx, in, n)
	if err != nil {
		return empty, report, err
	}
	m, err := DecodeV2(manifest)
	if err != nil {
		return empty, report, err
	}
	if _, err = bundleSizeV2(m, n); err != nil {
		return empty, report, err
	}
	batches := batchIndicesV2(m)
	for i, c := range m.Constituents {
		if err = binary.Read(in, binary.BigEndian, &n); err != nil {
			return empty, report, err
		}
		if n != uint64(c.ByteLength) {
			return empty, report, errors.New("V2 bundle constituent length mismatch")
		}
		if n > uint64(graphprovenance.MaxEnvelopeBytesV2+graphprovenance.MaxDiagnosticBytes) {
			return empty, report, errors.New("inherited V3 envelope byte limit")
		}
		raw, err := readRecordV2(ctx, in, n)
		if err != nil {
			return empty, report, err
		}
		if err = verifyCarrierV2(m, m.Batches[batches[i]], c, raw); err != nil {
			return empty, report, err
		}
		if visit != nil {
			if err = visit(c, raw); err != nil {
				return empty, report, err
			}
		}
	}
	var extra [1]byte
	if _, err = io.ReadFull(in, extra[:]); err != io.EOF {
		if err == nil {
			err = errors.New("trailing V2 bundle bytes")
		}
		return empty, report, err
	}
	if err = ctx.Err(); err != nil {
		return empty, report, err
	}
	return m, verifiedV2(), nil
}

// EncodeBundleV2 and DecodeBundleV2 are materializing conveniences for callers
// already holding the complete input. Prefer streaming APIs for large work.
func EncodeBundleV2(m ManifestV2, exact [][]byte) ([]byte, error) {
	manifest, err := EncodeCanonicalV2(m)
	if err != nil {
		return nil, err
	}
	size, err := bundleSizeV2(m, uint64(len(manifest)))
	if err != nil {
		return nil, err
	}
	// Only this []byte convenience requires a representable slice length;
	// WriteBundleV2/PublishFrom retain the uint64 streaming domain.
	if size > uint64(math.MaxInt) {
		return nil, ErrOverflowV2
	}
	source, err := sourceBytesV2(m, exact)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	_, _, err = WriteBundleV2(context.Background(), &out, m, source)
	if err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
func DecodeBundleV2(raw []byte) (BundleV2, error) {
	var out BundleV2
	m, report, err := WalkBundleV2(context.Background(), bytes.NewReader(raw), func(_ ConstituentV2, b []byte) error { out.Constituents = append(out.Constituents, b); return nil })
	if err != nil {
		return BundleV2{}, err
	}
	out.Manifest = m
	out.Verification = report
	out.ManifestRaw, err = EncodeCanonicalV2(m)
	return out, err
}
