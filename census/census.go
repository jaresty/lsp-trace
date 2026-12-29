// Package census owns acquisition and retained native evidence, independently of
// numerical structure and semantic inventory. Store capabilities belong to the host.
package census

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/internal/strictjson"
)

const Version = "lsp-trace.census.v1"
const ArtifactPrefix = "census-native-"
const Qualification = "Provider result-payload observations, not native wire frames or authenticated custody. CONTENT_SHA256; managed document version NOT_REPORTED; ANALYZED_VERSION_UNVERIFIED; authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED. Acquisition completion is scope-qualified, not repository completeness. Source content validation is selected-only."

var ErrInvalid = errors.New("census: invalid retained evidence or state")

type Objects interface {
	Publish([]byte) (sourceobject.Identity, error)
	Get(sourceobject.Identity) (sourceobject.Object, error)
}
type Dependencies struct {
	Artifacts *publication.Root
	Objects   Objects
}

func (d Dependencies) Validate() error {
	if d.Artifacts == nil || d.Objects == nil {
		return ErrInvalid
	}
	return d.Artifacts.ValidateObjectStore()
}

// Acquire returns after all provider and transport cleanup has completed. A valid
// partial record must accompany errors when available; errors never become ready.
type Acquire func(context.Context) (provider.Record, error)

type Manifest struct {
	Version       string
	Status        string
	Failure       string                    `json:",omitempty"`
	Evidence      *publication.StoredObject `json:",omitempty"`
	Qualification string
}
type artifact struct {
	Version  string
	Status   string
	Failure  string `json:",omitempty"`
	Provider provider.RetainedRecord
}

// Reference is the exact immutable acquisition object, including its byte length.
type Reference = publication.StoredObject

func identity(raw []byte) Reference {
	h := sha256.Sum256(raw)
	return Reference{ID: hex.EncodeToString(h[:]), Bytes: len(raw)}
}
func decode(raw []byte, v any) error {
	if !utf8.Valid(raw) {
		return ErrInvalid
	}
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return ErrInvalid
	}
	return nil
}

// retain is private: no public import can discard the callback's terminal outcome.
func retain(ctx context.Context, r provider.Record, d Dependencies, status, failure string) (Reference, error) {
	if ctx == nil {
		return Reference{}, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return Reference{}, err
	}
	if err := d.Validate(); err != nil {
		return Reference{}, err
	}
	retained, objects, err := provider.RetainRecord(r)
	if err != nil {
		return Reference{}, err
	}
	for _, o := range objects {
		if err := ctx.Err(); err != nil {
			return Reference{}, err
		}
		var got sourceobject.Identity
		if store, ok := d.Objects.(interface {
			PublishContext(context.Context, []byte) (sourceobject.Identity, error)
		}); ok {
			got, err = store.PublishContext(ctx, o.Bytes)
		} else {
			got, err = d.Objects.Publish(o.Bytes)
		}
		if err != nil {
			return Reference{}, err
		}
		if got != o.Identity {
			return Reference{}, ErrInvalid
		}
	}
	raw, err := json.Marshal(artifact{Version: Version, Status: status, Failure: failure, Provider: retained})
	if err != nil {
		return Reference{}, err
	}
	ref, err := publication.StoreObjectContext(ctx, d.Artifacts, ArtifactPrefix, raw)
	if err == nil && ref != identity(raw) {
		err = ErrInvalid
	}
	return ref, err
}

// Admit checks exact artifact bytes and retained shape, not global replay.
func load(ctx context.Context, ref Reference, d Dependencies) (artifact, error) {
	var a artifact
	if ctx == nil {
		return a, ErrInvalid
	}
	if err := d.Validate(); err != nil {
		return a, err
	}
	raw, err := publication.ReadObjectExactContext(ctx, d.Artifacts, ArtifactPrefix, ref)
	if err != nil {
		return a, err
	}
	if err = decode(raw, &a); err != nil {
		return a, err
	}
	canonical, _ := json.Marshal(a)
	if a.Version != Version || identity(raw) != ref || !bytes.Equal(raw, canonical) {
		return a, ErrInvalid
	}
	if a.Status != "ready" && a.Status != "failed" && a.Status != "canceled" || (a.Status == "ready") != (a.Failure == "") {
		return a, ErrInvalid
	}
	return a, provider.AdmitRetainedRecord(a.Provider)
}
func Admit(ctx context.Context, ref Reference, d Dependencies) (provider.RetainedRecord, error) {
	a, err := load(ctx, ref, d)
	return a.Provider, err
}

// Outcome is bound to the exact immutable reference, never inferred from a manifest.
func Outcome(ctx context.Context, ref Reference, d Dependencies) (Manifest, error) {
	a, err := load(ctx, ref, d)
	if err != nil {
		return Manifest{}, err
	}
	return Manifest{Version: Version, Status: a.Status, Failure: a.Failure, Evidence: &ref, Qualification: Qualification}, nil
}

// OpenReady is the library gate for structural derivation and inventory startup.
// Open remains available for diagnostic reads of valid failed or partial evidence.
func OpenReady(ctx context.Context, ref Reference, d Dependencies) (provider.RetainedRecord, *provider.ReferenceEvidence, error) {
	m, err := Outcome(ctx, ref, d)
	if err != nil {
		return provider.RetainedRecord{}, nil, err
	}
	if m.Status != "ready" {
		return provider.RetainedRecord{}, nil, fmt.Errorf("%w: census outcome %s", ErrInvalid, m.Status)
	}
	r, e, err := Open(ctx, ref, d)
	if err == nil && e.Failure() != "" {
		err = ErrInvalid
	}
	return r, e, err
}

// Lookup validates identity AND actual byte length on every access. It has no
// mutable validation cache and never reads a workspace or launches a provider.
type Lookup struct {
	Context context.Context
	Objects Objects
}

func (l Lookup) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	if l.Context == nil || l.Objects == nil {
		return sourceobject.Object{}, ErrInvalid
	}
	if err := l.Context.Err(); err != nil {
		return sourceobject.Object{}, err
	}
	var o sourceobject.Object
	var err error
	if s, ok := l.Objects.(interface {
		GetContext(context.Context, sourceobject.Identity) (sourceobject.Object, error)
	}); ok {
		o, err = s.GetContext(l.Context, id)
	} else {
		o, err = l.Objects.Get(id)
	}
	if err != nil {
		return o, err
	}
	if err = l.Context.Err(); err != nil {
		return sourceobject.Object{}, err
	}
	h := sha256.Sum256(o.Bytes)
	if o.Identity != id || uint64(len(o.Bytes)) != id.ByteLength || "sha256:"+hex.EncodeToString(h[:]) != id.Digest {
		return sourceobject.Object{}, ErrInvalid
	}
	return o, nil
}

// Open replays all global state/protocol dependencies. Source bodies are not global
// dependencies and remain deferred until a consumer explicitly selects them.
func Open(ctx context.Context, ref Reference, d Dependencies) (provider.RetainedRecord, *provider.ReferenceEvidence, error) {
	r, err := Admit(ctx, ref, d)
	if err != nil {
		return r, nil, err
	}
	if _, err = provider.GlobalReferenceObjects(r); err != nil {
		return r, nil, err
	}
	e, err := provider.ValidateRetained(r, Lookup{ctx, d.Objects})
	return r, e, err
}

// Capture exclusively creates a manifest, publishes acquiring before invoking the
// callback, and replaces it with a terminal state only after callback cleanup.
// The host exclusively guards the destination for the whole call. No retry exists.
func Capture(ctx context.Context, path string, d Dependencies, acquire Acquire) (Manifest, error) {
	m := Manifest{Version: Version, Status: "acquiring", Qualification: Qualification}
	if ctx == nil || acquire == nil || path == "" {
		return Manifest{}, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return Manifest{}, err
	}
	if err := d.Validate(); err != nil {
		return Manifest{}, err
	}
	raw, _ := json.Marshal(m)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return Manifest{}, err
	}
	_, err = f.Write(raw)
	err = errors.Join(err, f.Close())
	if err != nil {
		return m, err
	}
	r, acquireErr := acquire(ctx)
	err = errors.Join(acquireErr, ctx.Err())
	if r.Failure != "" {
		err = errors.Join(err, errors.New("census: provider reported failure"))
	}
	m.Status = "ready"
	if err != nil {
		m.Status = "failed"
		m.Failure = "acquisition failed; inspect retained diagnostics if available"
	}
	if ctx.Err() != nil {
		m.Status = "canceled"
		m.Failure = ctx.Err().Error()
	}
	ref, retainErr := retain(context.WithoutCancel(ctx), r, d, m.Status, m.Failure)
	// Cancellation observed before terminal publication qualifies the bound outcome.
	if ctx.Err() != nil && m.Status != "canceled" {
		m.Status = "canceled"
		m.Failure = ctx.Err().Error()
		err = errors.Join(err, ctx.Err())
		ref, retainErr = retain(context.WithoutCancel(ctx), r, d, m.Status, m.Failure)
	}
	if retainErr == nil {
		m.Evidence = &ref
	} else {
		err = errors.Join(err, retainErr)
		if m.Status == "ready" {
			m.Status = "failed"
			m.Failure = "retention failed; no usable census reference"
		}
	}
	raw, _ = json.Marshal(m)
	if saveErr := replace(path, raw); saveErr != nil {
		m.Status = "failed"
		m.Failure = "terminal publication failed; inspect the existing manifest"
		m.Evidence = nil
		return m, errors.Join(err, saveErr)
	}
	return m, err
}
func replace(path string, raw []byte) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".census-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	_, err = f.Write(raw)
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	return os.Rename(name, path)
}
func Read(ctx context.Context, path string, d Dependencies) (Manifest, error) {
	var m Manifest
	if ctx == nil {
		return m, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return m, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return m, err
	}
	if !info.Mode().IsRegular() {
		return m, ErrInvalid
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	if err = decode(raw, &m); err != nil {
		return m, err
	}
	if m.Version != Version || m.Qualification != Qualification {
		return m, ErrInvalid
	}
	switch m.Status {
	case "acquiring":
		if m.Evidence != nil || m.Failure != "" {
			return m, ErrInvalid
		}
		m.Status = "interrupted"
		m.Failure = "acquisition outcome unknown; no automatic retry"
	case "ready":
		if m.Evidence == nil || m.Failure != "" {
			return m, ErrInvalid
		}
	case "failed", "canceled":
		if m.Failure == "" {
			return m, ErrInvalid
		}
	default:
		return m, ErrInvalid
	}
	if m.Evidence != nil {
		bound, err := Outcome(ctx, *m.Evidence, d)
		if err != nil {
			return m, err
		}
		if bound.Status != m.Status || bound.Failure != m.Failure {
			return m, fmt.Errorf("%w: manifest/terminal outcome mismatch", ErrInvalid)
		}
		_, e, err := Open(ctx, *m.Evidence, d)
		if err != nil {
			return m, err
		}
		if m.Status == "ready" && e.Failure() != "" {
			return m, fmt.Errorf("%w: ready failure", ErrInvalid)
		}
	}
	return m, ctx.Err()
}
