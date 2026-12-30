package census

// captureSupportPath labels explicitly retained supporting source without
// changing selected-path selector admission.
func captureSupportPath(view CaptureInspection, path string) bool {
	if view.State == nil {
		return false
	}
	for _, s := range view.State.SupportSources {
		if s.Source.File.Path == path {
			return true
		}
	}
	return false
}
