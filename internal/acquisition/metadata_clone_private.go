package acquisition

import "bytes"

// CloneMetadataPrivate detaches mutable observation metadata without admitting a
// new supply or serializing native trust into a legacy receipt. Native sources
// contain identities only: this does not copy or acquire a source body.
func (s Supply) CloneMetadataPrivate() Supply {
	s.Observation = bytes.Clone(s.Observation)
	if s.semanticSource != nil {
		v := *s.semanticSource
		v.Version = cloneMetadataPointer(v.Version)
		v.Content = cloneMetadataPointer(v.Content)
		s.semanticSource = &v
	}
	if s.metadata != nil {
		v := copySupplyMetadata(*s.metadata)
		s.metadata = &v
	}
	return s
}

func cloneMetadataPointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// CloneMetadataPrivate preserves private selection state as well as detached
// exported locator positions; it grants no additional selection authority.
func (t Target) CloneMetadataPrivate() Target {
	t = t.CloneNativeSelectionMetadataPrivate()
	t.Locator.Line = cloneMetadataPointer(t.Locator.Line)
	t.Locator.Character = cloneMetadataPointer(t.Locator.Character)
	return t
}

// CloneMetadataPrivate copies scheduling/restrict-only state by value. The
// frozen query declaration remains shared immutable state, not a new credential.
func (r Request) CloneMetadataPrivate() Request {
	r.Root = r.Root.CloneMetadataPrivate()
	if r.RequiredTargets != nil {
		targets := make([]Target, len(r.RequiredTargets))
		for i, target := range r.RequiredTargets {
			targets[i] = target.CloneMetadataPrivate()
		}
		r.RequiredTargets = targets
	}
	r.Limits.MaxRequests = cloneMetadataPointer(r.Limits.MaxRequests)
	return r
}
