//go:build !darwin && !linux

package publication

// No mutable namespace metadata is produced on these platforms.
func (r *Root) RecognizePublicationMetadata(name string) (bool, error) {
	return false, nil
}
