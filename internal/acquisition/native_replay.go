package acquisition

import (
	sourceobject "lsp-trace/internal/sourceobject"
)

// SupplyMetadata describes an observed supply, not analyzed-source custody.
// VersionKnown distinguishes an absent version from a genuine zero version.
// Content is an identity only; selected-content verification is a separate gate.
type SupplyMetadata struct {
	OperationID                string
	URI, LanguageID, SessionID string
	Generation                 uint64
	Version                    int64
	VersionKnown               bool
	ObservationPresent         bool
	Status, NotificationMethod string
	Content                    *sourceobject.Identity
	EvidenceBytes              int
}

func copySupplyMetadata(m SupplyMetadata) SupplyMetadata {
	if m.Content != nil {
		v := *m.Content
		m.Content = &v
	}
	return m
}

// interruptionRecording is populated at scheduler decisions, not from reports.
type interruptionRecording struct {
	visits             map[string]int
	cache              []CacheQueryStop
	path               *PathInterruption
	acquisitionStopped bool
}

func (r *interruptionRecording) query(target string, d Direction) int {
	key := string(d) + ":" + target
	n := r.visits[key]
	r.visits[key] = n + 1
	return n
}

func (s Supply) observationPresent() bool {
	if s.semanticSource != nil {
		return s.semanticSource.ObservationPresent
	}
	if s.metadata != nil {
		return s.metadata.ObservationPresent
	}
	return len(s.Observation) > 0
}
