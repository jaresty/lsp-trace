package retainedresolver

import (
	"context"
	"errors"
	"os"

	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/retainedlifecycle"
	"lsp-trace/internal/retainedmanifest"
	"lsp-trace/internal/sourceobject"
)

const (
	CodeParentMissing Code = "PARENT_MISSING"
	CodeParentCorrupt Code = "PARENT_CORRUPT"
	CodeAmbiguous     Code = "AMBIGUOUS_SOURCE_OBSERVATION"
)

// NewNativeResolution performs one fresh semantic admission. Caller lookup is a
// host capability, never artifact-authored; selection must pass private membership.
func NewNativeResolution(ctx context.Context, root *publication.Root, raw []byte, maxParentBytes *uint64, dependencies Dependencies, observe func(graphprovenance.NativeObjectRole, sourceobject.Identity)) (func(string, string) (Result, error), error) {
	if ctx == nil || root == nil {
		return nil, fail(CodeInvalidRequest, errors.New("host context/root required"))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if maxParentBytes != nil && *maxParentBytes == 0 {
		return nil, fail(CodeInvalidRequest, errors.New("explicit parent limit must be positive"))
	}
	metadata, err := retainedmanifest.CheckMetadataV2(raw)
	if err != nil {
		return nil, fail(CodeManifestMismatch, err)
	}
	if maxParentBytes != nil && uint64(metadata.Parent.Object.Bytes) > *maxParentBytes {
		return nil, fail(CodeLimit, errors.New("parent exceeds caller limit"))
	}
	m, opened, err := retainedmanifest.AdmitNativeReference(ctx, root, raw, graphprovenance.NativeRetentionLimits{MaxParentBytes: maxParentBytes}, observe)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var parentError *graphprovenance.NativeParentError
		if errors.As(err, &parentError) {
			code := CodeParentCorrupt
			switch {
			case errors.Is(err, os.ErrNotExist):
				code = CodeParentMissing
			case errors.Is(err, os.ErrPermission):
				code = CodeResolutionFailed
			case errors.Is(err, publication.ErrBoundFilePolicy):
				code = CodeCustodyMismatch
			}
			return nil, fail(code, err)
		}
		return nil, fail(CodeManifestMismatch, err)
	}
	if dependencies.Objects == nil {
		store, err := sourceobject.NewUnbounded(root)
		if err != nil {
			return nil, fail(CodeInvalidRequest, err)
		}
		dependencies.Objects = store
	}
	id := digest(raw)
	return func(binding, observation string) (Result, error) {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		result, err := resolveMixedAdmitted(m, id, binding, observation, dependencies, opened)
		if e := ctx.Err(); e != nil {
			return Result{}, e
		}
		return result, err
	}, nil
}

func resolveMixedAdmitted(m retainedmanifest.ManifestV2, manifestID, bindingID, observationID string, dependencies Dependencies, opened graphprovenance.NativeOpened) (Result, error) {
	var candidates []string
	found := false
	for _, b := range m.Bindings {
		if b.ID == bindingID {
			candidates = b.Candidates
			found = true
			break
		}
	}
	if !found {
		return Result{}, fail(CodeEntryMissing, errors.New("typed binding absent"))
	}
	if observationID == "" {
		if len(candidates) == 0 {
			return Result{}, fail(CodeUnavailable, errors.New("source observation unavailable"))
		}
		if len(candidates) != 1 {
			return Result{}, fail(CodeAmbiguous, errors.New("explicit candidate observation required"))
		}
		observationID = candidates[0]
	}
	allowed := false
	for _, id := range candidates {
		if id == observationID {
			allowed = true
		}
	}
	if !allowed {
		return Result{}, fail(CodeCustodyMismatch, errors.New("observation is not a binding candidate"))
	}
	var observation retainedmanifest.ObservationV2
	for _, o := range m.Observations {
		if o.ID == observationID {
			observation = o
			break
		}
	}
	if observation.Source == nil {
		return Result{}, fail(CodeUnavailable, errors.New("observation has no retained source identity"))
	}
	if dependencies.Objects == nil {
		return Result{}, fail(CodeInvalidRequest, errors.New("source lookup required"))
	}
	if dependencies.Git != nil {
		return Result{}, fail(CodeClassMismatch, errors.New("mixed source objects do not select Git fallback"))
	}
	if dependencies.Lifecycle != nil {
		if err := classifyLifecycle(dependencies.Lifecycle.State(retainedlifecycle.Key{ManifestDigest: manifestID, EntryID: bindingID})); err != nil {
			return Result{}, err
		}
	}
	if !graphprovenance.NativeSourceMember(opened, *observation.Source) {
		return Result{}, fail(CodeCustodyMismatch, errors.New("source is not in admitted native membership"))
	}
	object, err := dependencies.Objects.Get(*observation.Source)
	if err != nil {
		return Result{}, classifyLookup(err)
	}
	if object.Identity != *observation.Source || uint64(len(object.Bytes)) != observation.Source.ByteLength || digest(object.Bytes) != observation.Source.Digest {
		return Result{}, fail(CodeIdentityMismatch, errors.New("selected source differs from exact reference"))
	}
	return Result{EntryID: bindingID, StorageClass: observation.StorageClass, CustodyIdentity: ContentCustodyIdentity(observation.StorageClass, *observation.Source), Object: sourceobject.Object{Identity: object.Identity, Bytes: append([]byte(nil), object.Bytes...)}}, nil
}
