package captureset

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"lsp-trace/internal/publication"
	"lsp-trace/internal/strictjson"
)

const pageMagicV2 = "LSPCSP02"
const pageHeaderV2 = 8 + 8 + sha256.Size
const pagePrefixV2 = "capture-sets/v2/pages/sha256/"
const publicationVersionV2 = "lsp-trace.capture-set-pages.v2"

// Only the final root record commits the capture set. Content-addressed pages
// are tentative staging, not independently resolvable capture-set evidence.
// Failed publications can leave orphan pages; deleting shared pages here would
// race another publication. Garbage collection requires a separate owner.
type publicationIndexV2 struct {
	SchemaVersion    string `json:"schema_version"`
	LogicalDigest    string `json:"logical_digest"`
	BundleSHA256     string `json:"bundle_sha256"`
	BundleByteLength uint64 `json:"bundle_byte_length"`
	PageCount        uint64 `json:"page_count"`
	LastPage         string `json:"last_page"`
}

// A bound derived from this fixed record's field types, NOT a bundle-size cap.
func indexByteExtentV2() int64 {
	d := "sha256:" + strings.Repeat("f", 64)
	b, _ := json.Marshal(publicationIndexV2{publicationVersionV2, d, d, math.MaxUint64, math.MaxUint64, strings.Repeat("f", 64)})
	return int64(len(b) + 1)
}
func indexBytesV2(v publicationIndexV2) []byte { b, _ := json.Marshal(v); return append(b, '\n') }
func parseIndexV2(raw []byte) (publicationIndexV2, error) {
	var v publicationIndexV2
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return v, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil {
		return v, err
	}
	if !bytes.Equal(raw, indexBytesV2(v)) || v.SchemaVersion != publicationVersionV2 || !validDigest(v.LogicalDigest) || !validDigest(v.BundleSHA256) || v.BundleByteLength == 0 || v.PageCount != (v.BundleByteLength-1)/transferBytesV2+1 || !lowerHexV2(v.LastPage) {
		return v, errors.New("invalid V2 publication index")
	}
	return v, nil
}
func lowerHexV2(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
func pageSelectorV2(d string) string { return pagePrefixV2 + d + ".page" }

type pageWriterV2 struct {
	ctx          context.Context
	root         *publication.Root
	trace        publication.BoundFileTrace
	pending      []byte
	previous     [sha256.Size]byte
	count, bytes uint64
}

func (w *pageWriterV2) Write(p []byte) (int, error) {
	done := 0
	for len(p) > 0 {
		if err := w.ctx.Err(); err != nil {
			return done, err
		}
		n := transferBytesV2 - len(w.pending)
		if n > len(p) {
			n = len(p)
		}
		total, err := checkedAddV2(w.bytes, uint64(n))
		if err != nil {
			return done, err
		}
		w.pending = append(w.pending, p[:n]...)
		p = p[n:]
		done += n
		w.bytes = total
		if len(w.pending) == transferBytesV2 {
			if err = w.flush(); err != nil {
				return done, err
			}
		}
	}
	return done, nil
}
func (w *pageWriterV2) flush() error {
	if len(w.pending) == 0 {
		return w.ctx.Err()
	}
	count, err := checkedAddV2(w.count, 1)
	if err != nil {
		return err
	}
	raw := make([]byte, pageHeaderV2+len(w.pending))
	copy(raw, pageMagicV2)
	binary.BigEndian.PutUint64(raw[8:16], w.count)
	copy(raw[16:pageHeaderV2], w.previous[:])
	copy(raw[pageHeaderV2:], w.pending)
	sum := sha256.Sum256(raw)
	selector := pageSelectorV2(hex.EncodeToString(sum[:]))
	verify := func(got []byte) error {
		if err := w.ctx.Err(); err != nil {
			return err
		}
		if !bytes.Equal(got, raw) {
			return errors.New("V2 staged page mismatch")
		}
		return nil
	}
	receipt, err := publication.PublishBoundFile(w.root, selector, raw, verify)
	if errors.Is(err, os.ErrExist) {
		var got []byte
		got, err = publication.ReadVerifiedBoundFileCheckedContext(w.ctx, w.root, selector, int64(len(raw)))
		if err == nil {
			err = verify(got)
		}
	} else if err == nil && (receipt == nil || !receipt.NamespaceAtomic || receipt.VerificationStatus != "VERIFIED" || receipt.DirectorySyncStatus != publication.DirectorySyncComplete || receipt.CloseStatus != publication.CloseComplete) {
		err = errors.New("V2 page storage/verification incomplete")
	}
	if err != nil {
		return err
	}
	w.previous = sum
	w.count = count
	w.pending = w.pending[:0]
	if w.trace != nil {
		w.trace(publication.BoundFileTraceEvent{Stage: "PAGE", Result: "STAGED", OK: true})
	}
	return w.ctx.Err()
}

type pageRefV2 struct {
	digest  string
	ordinal uint64
	payload int
}

func readPageV2(ctx context.Context, root *publication.Root, ref pageRefV2) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !lowerHexV2(ref.digest) {
		return nil, errors.New("invalid V2 page identity")
	}
	raw, err := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, pageSelectorV2(ref.digest), pageHeaderV2+transferBytesV2)
	if err != nil {
		return nil, err
	}
	if len(raw) != pageHeaderV2+ref.payload || string(raw[:8]) != pageMagicV2 || binary.BigEndian.Uint64(raw[8:16]) != ref.ordinal || rawDigest(raw)[7:] != ref.digest {
		return nil, errors.New("V2 page length/order/digest mismatch")
	}
	return raw, ctx.Err()
}

// Follow the reverse chain retaining references only. Never allocate from the
// untrusted declared page count. Every additional reference costs a real,
// verified page read; ordinal/size checks fail early on invented huge counts.
func pageRefsV2(ctx context.Context, root *publication.Root, index publicationIndexV2) ([]pageRefV2, error) {
	refs := []pageRefV2{}
	head := index.LastPage
	for remaining := index.PageCount; remaining > 0; remaining-- {
		payload := transferBytesV2
		if remaining == index.PageCount {
			payload = int((index.BundleByteLength-1)%transferBytesV2) + 1
		}
		ref := pageRefV2{head, remaining - 1, payload}
		raw, err := readPageV2(ctx, root, ref)
		if err != nil {
			return nil, err
		}
		if len(refs) == math.MaxInt {
			return nil, ErrOverflowV2
		}
		refs = append(refs, ref)
		head = hex.EncodeToString(raw[16:pageHeaderV2])
		if remaining == 1 && head != strings.Repeat("0", 64) {
			return nil, errors.New("V2 page genesis mismatch")
		}
	}
	return refs, nil
}

type pageReaderV2 struct {
	ctx      context.Context
	root     *publication.Root
	refs     []pageRefV2
	position int
	pending  []byte
}

func (r *pageReaderV2) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) == 0 {
		return 0, nil
	}
	if len(r.pending) == 0 {
		if r.position < 0 {
			return 0, io.EOF
		}
		raw, err := readPageV2(r.ctx, r.root, r.refs[r.position])
		if err != nil {
			return 0, err
		}
		r.position--
		r.pending = raw[pageHeaderV2:]
	}
	n := copy(p, r.pending)
	r.pending = r.pending[n:]
	return n, nil
}

type hashCountWriterV2 struct {
	h io.Writer
	n uint64
}

func (w *hashCountWriterV2) Write(p []byte) (int, error) {
	n, err := checkedAddV2(w.n, uint64(len(p)))
	if err != nil {
		return 0, err
	}
	wrote, err := w.h.Write(p)
	w.n = n
	return wrote, err
}
func (p *PublisherV2) readIndexV2(ctx context.Context, selector string, raw []byte, visit func(ConstituentV2, []byte) error) (ManifestV2, VerificationV2, error) {
	empty := ManifestV2{}
	no := VerificationV2{}
	index, err := parseIndexV2(raw)
	if err != nil {
		return empty, no, err
	}
	refs, err := pageRefsV2(ctx, p.root, index)
	if err != nil {
		return empty, no, err
	}
	r := &pageReaderV2{ctx: ctx, root: p.root, refs: refs, position: len(refs) - 1}
	h := sha256.New()
	count := &hashCountWriterV2{h: h}
	m, report, err := WalkBundleV2(ctx, io.TeeReader(r, count), visit)
	if err != nil {
		return empty, no, err
	}
	if count.n != index.BundleByteLength || fmt.Sprintf("sha256:%x", h.Sum(nil)) != index.BundleSHA256 || m.LogicalDigest != index.LogicalDigest || CaptureSetPublicationSelectorV2(m) != selector {
		return empty, no, errors.New("V2 published stream identity mismatch")
	}
	return m, report, ctx.Err()
}
