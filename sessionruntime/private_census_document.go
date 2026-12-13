package sessionruntime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"lsp-trace/internal/acquisition"
)

// censusDocuments is single-coordinator owned. No ordinary receipt reader accepts
// its references: the trusted root must eventually come from a partition receipt.
type censusDocuments map[[32]byte][]byte

type censusRequestV1 struct {
	Format   string
	Request  acquisition.AcquisitionContext
	Locator  acquisition.Locator
	Original [32]byte
	Size     int
}

// Params must be encoded as bytes, never as RawMessage, which Marshal compacts.
type censusOriginalV1 struct {
	Format string
	DocumentSupply
	Params []byte
}

func (s *PrivateDiscoverySession) captureCensusDocument(ctx context.Context, ac acquisition.AcquisitionContext, l acquisition.Locator, table censusDocuments) (acquisition.Supply, error) {
	return s.withFolderSupply(ctx, ac, l, func(w *privateDiscoveryWindow, src *DocumentSupply, l acquisition.Locator) (acquisition.Supply, error) {
		if table == nil || ac.ID == "" {
			return acquisition.Supply{}, ErrPrivateDiscovery
		}
		// Prepay the encoding and comparison, including repeat observations and
		// failed attempts. JSON string escaping costs at most six bytes per byte.
		// The fixed allowance covers keys, numbers, and the encoded digest.
		work := uint64(2048)
		for _, n := range []int{len(ac.ID), len(ac.SessionID), len(ac.PositionEncoding), len(l.URI), len(l.Symbol), len(l.LanguageID), len(src.Classification), len(src.SessionID), len(src.URI), len(src.Method), len(src.Params), len(src.Content)} {
			if uint64(n) > (^uint64(0)-work)/8 {
				return acquisition.Supply{}, ErrPrivateDiscovery
			}
			work += 8 * uint64(n)
		}
		if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, work}) {
			return acquisition.Supply{}, ErrPrivateDiscovery
		}
		raw, err := json.Marshal(censusOriginalV1{"census-document/v1", *src, src.Params})
		if err != nil {
			return acquisition.Supply{}, err
		}
		key := sha256.Sum256(raw)
		ref, err := json.Marshal(censusRequestV1{"census-supply/v1", ac, l, key, len(raw)})
		if err != nil || len(ref) > 65536 {
			return acquisition.Supply{}, ErrPrivateDiscovery
		}
		retained := uint64(len(ref))
		old, exists := table[key]
		if !exists {
			retained += uint64(len(raw))
		} else if !bytes.Equal(old, raw) {
			return acquisition.Supply{}, ErrPrivateDiscovery
		}
		if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.RetainedBytes, retained}) {
			return acquisition.Supply{}, ErrPrivateDiscovery
		}
		if !exists {
			table[key] = raw
		}
		return acquisition.Supply{URI: l.URI, LanguageID: l.LanguageID, Observation: ref}, nil
	})
}

// MatchesArchivedSupply compares a previously authenticated document with an
// ordered target's request-bound supply. URI or content equality alone is not
// sufficient: another target in the same document has a different locator.
func MatchesArchivedSupply(ac acquisition.AcquisitionContext, l acquisition.Locator, supply acquisition.Supply, d DocumentSupply) bool {
	if d.SessionID != ac.SessionID || d.Generation != ac.Generation || d.URI != l.URI || supply.URI != l.URI || supply.LanguageID != l.LanguageID {
		return false
	}
	raw, err := json.Marshal(censusOriginalV1{"census-document/v1", d, d.Params})
	if err != nil {
		return false
	}
	ref, err := json.Marshal(censusRequestV1{"census-supply/v1", ac, l, sha256.Sum256(raw), len(raw)})
	return err == nil && bytes.Equal(supply.Observation, ref)
}

// replay takes an independently held expected reference digest, not one computed
// from the supplied reference. Charge reads before examining record contents.
func (t censusDocuments) replay(root [32]byte, ref []byte, ac acquisition.AcquisitionContext, l acquisition.Locator, work *uint64) (*DocumentSupply, error) {
	if work == nil || len(ref) > 65536 || *work < uint64(len(ref)) {
		return nil, ErrPrivateDiscovery
	}
	*work -= uint64(len(ref))
	if sha256.Sum256(ref) != root {
		return nil, ErrPrivateDiscovery
	}
	var r censusRequestV1
	if json.Unmarshal(ref, &r) != nil {
		return nil, ErrPrivateDiscovery
	}
	want, e := json.Marshal(censusRequestV1{"census-supply/v1", ac, l, r.Original, r.Size})
	if e != nil || !bytes.Equal(want, ref) {
		return nil, ErrPrivateDiscovery
	}
	raw, ok := t[r.Original]
	if !ok || len(raw) != r.Size || *work < uint64(len(raw)) {
		return nil, ErrPrivateDiscovery
	}
	*work -= uint64(len(raw))
	if sha256.Sum256(raw) != r.Original {
		return nil, ErrPrivateDiscovery
	}
	var o censusOriginalV1
	if json.Unmarshal(raw, &o) != nil || o.Format != "census-document/v1" || o.SessionID != ac.SessionID || o.Generation != ac.Generation || o.URI != l.URI {
		return nil, ErrPrivateDiscovery
	}
	o.DocumentSupply.Params = o.Params
	return &o.DocumentSupply, nil
}
