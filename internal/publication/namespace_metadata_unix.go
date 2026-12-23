//go:build darwin || linux

package publication

import (
	"errors"
	"golang.org/x/sys/unix"
)

// RecognizePublicationMetadata recognizes only the immediate persistent CAS lock.
// Recognition validates the existing entry with the writer's metadata/identity
// contract. It never creates, locks, removes or repairs an entry. Callers must
// propagate errors; unknown names remain application-owned inspection inputs.
func (r *Root) RecognizePublicationMetadata(name string) (recognized bool, err error) {
	if name != ".lsp-trace-candidate-publication.lock" {
		return false, nil
	}
	if err := r.ValidatePrivate(); err != nil {
		return true, err
	}
	parent, err := unix.Dup(int(r.file.Fd()))
	if err != nil {
		return true, err
	}
	defer func() { err = errors.Join(err, unix.Close(parent)) }()
	fd, err := unix.Openat(parent, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return true, err
	}
	defer func() { err = errors.Join(err, unix.Close(fd)) }()
	substituted, err := casLockSubstituted(parent, fd, r.info)
	if substituted {
		err = errors.Join(err, ErrLockSubstitution)
	}
	return true, err
}
