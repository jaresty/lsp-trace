package sessionruntime

import "lsp-trace/internal/lsp"

// FolderCandidate is a producer observation, not authority to query a target.
type FolderCandidate struct {
	FileOrdinal, Ordinal, Kind       int
	Path, URI, Name, Outcome, Reason string
	Declaration, Selection           lsp.Range
	SourceDigest                     [32]byte
}

// A zero observation is unknown, unlike an observed empty range. Rows are
// copied on both sides of the window; a caller cannot revise frozen evidence.
type FolderCandidateObservation struct{ data *folderCandidateData }
type folderCandidateData struct {
	rows    []FolderCandidate
	partial bool
}

func (o FolderCandidateObservation) Read() (rows []FolderCandidate, partial, observed bool) {
	if o.data == nil {
		return nil, false, false
	}
	return append([]FolderCandidate(nil), o.data.rows...), o.data.partial, true
}

const MaxFolderCandidateRows = 100

// StageFolderCandidates is one-shot, while the producer owns the active window.
// Bind each row to the exact staged document; never reconstruct a digest from disk.
func (s *PrivateDiscoverySession) StageFolderCandidates(rows []FolderCandidate, partial bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.candidates.data != nil || len(rows) > MaxFolderCandidateRows {
		return ErrPrivateDiscovery
	}
	bytes := uint64(64)
	for i, row := range rows {
		if row.Ordinal < 0 || row.FileOrdinal < 0 || i > 0 && rows[i-1].Ordinal >= row.Ordinal || len(row.Name)+len(row.Path)+len(row.URI)+len(row.Outcome)+len(row.Reason) > 8192 {
			return ErrPrivateDiscovery
		}
		bytes += uint64(256 + len(row.Name) + len(row.Path) + len(row.URI) + len(row.Outcome) + len(row.Reason))
	}
	w := s.client.w
	if w == nil || !w.work(bytes) || !w.spend(&w.remaining.RetainedBytes, bytes) {
		return ErrPrivateDiscovery
	}
	out := make([]FolderCandidate, 0, len(rows))
	for _, row := range rows {
		found := false
		for j, m := range s.members {
			if m.Path == row.Path && m.URI == row.URI && j < len(s.digests) && s.supplied[m.URI] && s.digestAvailable[j] {
				row.SourceDigest = s.digests[j]
				found = true
				break
			}
		}
		if !found {
			return ErrPrivateDiscovery
		}
		out = append(out, row)
	}
	s.candidates = FolderCandidateObservation{&folderCandidateData{out, partial}}
	return nil
}
