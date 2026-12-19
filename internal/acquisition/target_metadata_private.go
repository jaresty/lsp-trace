package acquisition

// CloneNativeSelectionMetadataPrivate preserves existing native selection flags
// and detaches private selection metadata without creating selection authority.
// Exported fields retain their ordinary value-copy semantics; a caller cloning
// the complete metadata graph must separately detach exported mutable fields.
func (t Target) CloneNativeSelectionMetadataPrivate() Target {
	if t.referenceSelection != nil {
		selection := *t.referenceSelection
		t.referenceSelection = &selection
	}
	return t
}
