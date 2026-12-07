package censussourceplan

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"hash"
	"lsp-trace/internal/censusacquisition"
)

// OrderedIdentity accepts already sorted, canonical members. Its transcript is
// byte-for-byte Build's v1 envelope, without retaining the file list.
type OrderedIdentity struct {
	workspace, last string
	h               hash.Hash
	closed          bool
	maxEncoded      int
}

func NewOrderedIdentity(workspace string, size int) (*OrderedIdentity, error) {
	if size < 1 || size > MaxPartitionSize {
		return nil, ErrInvalidPartitionSize
	}
	b, e := json.Marshal(identityEnvelope{Policy: policyVersion, PartitionSize: size, Files: []censusacquisition.SourceFile{}})
	if e != nil || !bytes.HasSuffix(b, []byte("[]}")) {
		return nil, ErrInvalidIdentity
	}
	h := sha256.New()
	h.Write(b[:len(b)-2])
	return &OrderedIdentity{workspace: workspace, h: h}, nil
}
func (x *OrderedIdentity) Append(f censusacquisition.SourceFile) error {
	if x.closed {
		return ErrInvalidIdentity
	}
	if err := validate(f, x.workspace); err != nil {
		return err
	}
	k := platformPathKey(f.Path)
	if x.last != "" && k <= x.last {
		return ErrDuplicateIdentity
	}
	b, e := json.Marshal(f)
	if e != nil {
		return e
	}
	if x.last != "" {
		x.h.Write([]byte{','})
	}
	x.h.Write(b)
	x.maxEncoded = max(x.maxEncoded, len(b))
	x.last = k
	return nil
}

// MaxEncodedFileBytes measures bytes already written to the identity hash.
func (x *OrderedIdentity) MaxEncodedFileBytes() int { return x.maxEncoded }

func (x *OrderedIdentity) Finish() (string, error) {
	if x.closed || x.last == "" {
		return "", ErrInvalidIdentity
	}
	x.closed = true
	x.h.Write([]byte("]}"))
	return fmt.Sprintf("sha256:%x", x.h.Sum(nil)), nil
}
