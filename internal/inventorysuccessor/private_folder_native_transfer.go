package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"time"
)

// PrivateRetainedNativeCallsV1 is a completed conversion of runtime originals.
// Public artifact selectors are diagnostics, not a substitute issuance token.
type PrivateRetainedNativeCallsV1 struct{ state *privateRetainedNativeCallsV1 }
type privateRetainedNativeCallsV1 struct {
	acquisition *privateDiscoveryOperationV2
	index       int
	native      PrivateNativeCallsResultV2
	summary     PrivateRetainedNativeSummaryV1
}
type PrivateRetainedNativeSummaryV1 struct {
	RetentionDisposition         string                   `json:",omitempty"`
	OriginalEncoding             string                   `json:",omitempty"`
	URI                          string                   `json:"uri"`
	OriginalRequestIDs           [3]uint64                `json:"original_request_ids"`
	CompositeSelector            string                   `json:"composite_selector"`
	ProofSelector                string                   `json:"proof_selector"`
	Original                     publication.StoredObject `json:"original"`
	Generation                   uint64                   `json:"generation"`
	IncomingEmpty, OutgoingEmpty bool
	ConversionUnavailable        bool
}

func (r PrivateRetainedNativeCallsV1) Summary() (PrivateRetainedNativeSummaryV1, bool) {
	if r.state == nil {
		return PrivateRetainedNativeSummaryV1{}, false
	}
	return r.state.summary, true
}

// TransferLocalFolderNativeCallsV1 uses invocation consent for ONE fresh native
// conversion, not another provider execution or a reuse of discovery funding.
// Its quote is bounded by the existing mixed-input logical allowance. Provider
// coordinates are zero because the shared constructor body performs no RPC.
// Bootstrap uses the existing local initialize/reserve/readback idiom; the
// original completed acquisition and private one-shot slot are both required.
func TransferLocalFolderNativeCallsV1(ctx context.Context, root *publication.Root, acquisition PrivateDiscoveryOperationV2, index int) (result PrivateRetainedNativeCallsV1, err error) {
	return transferLocalFolderNativeCallsV1(ctx, root, acquisition, index, nil)
}

// funding is constructed only after consumption of a fresh parent CAS proof.
func transferLocalFolderNativeCallsV1(ctx context.Context, root *publication.Root, acquisition PrivateDiscoveryOperationV2, index int, funding *inventorySelectedFundingV1) (PrivateRetainedNativeCallsV1, error) {
	return transferLocalFolderNativeCallsPolicyV2(ctx, root, acquisition, index, funding, nil)
}

func transferLocalFolderNativeCallsPolicyV2(ctx context.Context, root *publication.Root, acquisition PrivateDiscoveryOperationV2, index int, funding *inventorySelectedFundingV1, retention *retainedOriginalBindingV2) (result PrivateRetainedNativeCallsV1, err error) {
	if ctx == nil || ctx.Err() != nil || root == nil || acquisition.state == nil || index < 0 || index >= 128 {
		return result, ErrPrivateNativeConstructorV2
	}
	s := acquisition.state
	s.mu.Lock()
	if !s.completed || s.executionErr != nil || s.observation.Failed || !s.observation.CleanupJoined || s.nativeClaimed[index] || index >= s.observation.OwnedMethods.NativeCallCount() || root == s.owner.k.root {
		s.mu.Unlock()
		return result, ErrPrivateNativeConstructorV2
	}
	charge, err := privateRetainedMixedQuoteV1(time.Now(), s.binding.Deadline)
	framesV3 := retention != nil && retention.Policy == InventoryOriginalRetentionPolicyV3
	if retention != nil && !(framesV3 && validOriginalBindingV3(*retention) || !framesV3 && retention.valid()) {
		s.mu.Unlock()
		return result, ErrPrivateNativeConstructorV2
	}
	if err == nil && retention != nil {
		var delta [14]uint64
		var ok bool
		if framesV3 {
			_, delta, ok = retainedOriginalSupplementV3(retainedOriginalMaxBytesV3, 1)
		} else {
			_, delta, ok = retainedFrameSupplementV2(3*131072, 1)
		}
		if !ok {
			s.mu.Unlock()
			return result, ErrPrivateNativeConstructorV2
		}
		charge, err = addCountersV2(charge, countersFromV2(delta))
	}
	if err != nil || funding != nil && (!hashV2(funding.decision) || !charge.within(funding.ceiling)) {
		s.mu.Unlock()
		return result, ErrPrivateNativeConstructorV2
	}
	s.nativeClaimed[index] = true // failed/uncertain transfer cannot obtain a new grant
	owned, binding, originalAttempt := s.observation.OwnedMethods, s.binding, s.attempt
	s.mu.Unlock()
	execution, cancel := context.WithDeadline(ctx, binding.Deadline)
	defer cancel()
	// Existing 128MiB native/proof, 8MiB source and bounded verification terms
	// cover this one constructor, two source views, proof and exact readbacks.
	domain := "local-folder-native-transfer.v1/"
	attempt := hashLabelV2(fmt.Sprintf("%s%s/%d", domain, originalAttempt, index))
	j := jobV2{Schema: jobSchemaV2, StableID: attempt, Application: hashLabelV2(domain + "census"), Scope: hashLabelV2(domain + "one-original-two-views"), SourceAuthorization: binding.DenominatorDigest, RevisionPolicy: hashLabelV2(domain + binding.Revision), EvidencePolicies: []string{hashLabelV2(domain + "actual-originals")}, ProviderPolicies: []string{hashLabelV2(domain + binding.RuntimeFingerprint)}, SemanticPolicies: []string{hashLabelV2(domain + "no-semantic-continuation")}, Privacy: hashLabelV2(domain + "private"), Retention: hashLabelV2(domain + "one-shot"), ResourceRules: hashLabelV2(domain + "existing-mixed-ceiling-no-provider"), Origin: "NEW_EMPTY"}
	job, err := sealV2(&j)
	if err != nil {
		return result, err
	}
	decision := hashLabelV2(domain + "invocation-consent/" + attempt)
	if funding != nil {
		decision = funding.decision
	}
	a := authorizationV2{Schema: authorizationSchemaV2, Job: j.Identity, Revision: 1, Previous: noneV2, BoundHead: noneV2, Ceiling: charge, MaxTranche: charge, MaxWindows: 1, MaxWindowNS: charge.ActiveNS, Expires: binding.Deadline.UnixNano(), Decision: decision, Assurance: assuranceV2}
	auth, err := sealV2(&a)
	if err != nil {
		return result, err
	}
	verification := PrivateManagedInputVerificationV2{Records: 4096, Bytes: 64 << 20, Work: 16384}
	ready, err := InitializePrivateReadyV2(execution, root, job, auth, PrivateReadyDecisionAssertionV2{Job: j.Identity, Authorization: a.Identity, Reference: decision}, verification)
	if err != nil {
		return result, err
	}
	k := &kernelV2{root: root}
	limits := verificationLimitsV2{verification.Records, verification.Bytes, verification.Work}
	pending, err := k.reserve(execution, j, ready.ConfirmedHead(), attempt, charge, binding.Deadline.UnixNano(), time.Now().UnixNano(), limits)
	if err != nil {
		return result, err
	}
	unfinished := true
	defer func() {
		if unfinished {
			_, failure := k.observe(execution, j, pending.Identity, attempt, "FAILED", time.Now().UnixNano(), limits)
			err = errors.Join(err, failure)
		}
		if err != nil {
			result = PrivateRetainedNativeCallsV1{}
		}
	}()
	checked, err := k.reopen(execution, j, limits)
	if err != nil || checked.Identity != pending.Identity || checked.Disposition != "PENDING" || checked.Attempt != attempt || checked.Charged != charge {
		return result, errors.Join(ErrPrivateNativeConstructorV2, err)
	}
	// Branch only after the existing full grant and child reservation. An old
	// transfer failure never falls through to the retention API.
	// V3 is retention-only: it never asks the old source-closure/conversion
	// path to decide using separately held protocol fields.
	retainOnly := framesV3 || retention != nil && !owned.NativeCallsSourceClosedV2(execution, index)
	var v sessionruntime.PrivateDirectionalEvidenceViewV2
	var frames sessionruntime.PrivateDirectionalOriginalFramesV3
	var originalBytes []byte
	if framesV3 {
		var token sessionruntime.PrivateRetainedDirectionalOriginalV3
		token, err = owned.TakeNativeCallsForRetentionV3(execution, index)
		if err == nil {
			frames, err = token.Take(execution)
		}
	} else if retainOnly {
		var token sessionruntime.PrivateRetainedDirectionalOriginalV2
		token, err = owned.TakeNativeCallsForRetentionV2(execution, index)
		if err == nil {
			v, err = token.Take(execution)
		}
	} else {
		v, err = owned.TakeNativeCalls(execution, index)
	}
	if err != nil {
		return result, err
	}
	if framesV3 {
		originalBytes, v, err = encodeRetainedOriginalV3(frames, *retention)
	} else if retention != nil {
		originalBytes, err = encodeRetainedOriginalV2(v, *retention)
	} else {
		originalBytes, err = json.Marshal(v)
	}
	if err != nil || len(originalBytes) > 16<<20 {
		return result, ErrPrivateNativeConstructorV2
	}
	original, err := storeRetainedOriginalReadbackV2(originalBytes,
		func(raw []byte) (publication.StoredObject, error) {
			return publication.StoreObject(root, "inventory-retained-original-", raw)
		},
		func(ref publication.StoredObject) ([]byte, error) {
			return publication.ReadObject(root, "inventory-retained-original-", ref)
		})
	if err != nil {
		return result, err
	}
	empty := func(raw []byte) bool {
		raw = bytes.TrimSpace(raw)
		return bytes.Equal(raw, []byte("[]")) || bytes.Equal(raw, []byte("null"))
	}
	if framesV3 {
		empty = retainedEmptyResultV3
	}
	summary := PrivateRetainedNativeSummaryV1{URI: v.Request.URI, Original: original, Generation: v.Session.Generation, IncomingEmpty: empty(v.Requests[1].Result), OutgoingEmpty: empty(v.Requests[2].Result)}
	if framesV3 {
		summary.OriginalEncoding = retainedOriginalEnvelopeSchemaV3
	} else if retention != nil {
		summary.OriginalEncoding = retainedOriginalEnvelopeSchemaV2
	}
	for i, r := range v.Requests {
		summary.OriginalRequestIDs[i] = r.RequestID
	}
	var native PrivateNativeCallsResultV2
	var conversionErr error
	if retainOnly {
		// Deliberately do not enter the constructor, even to obtain a refusal.
		conversionErr = ErrPrivateNativeConstructorV2
	} else {
		native, conversionErr = constructNativeCallsFromOwnedViewPrivateV2(execution, PrivateNativeCallsRequestV2{Session: v.Session, Directional: v.Request, Revision: binding.Revision, Privacy: "PRIVATE"}, v, true)
	}
	if conversionErr != nil {
		if funding == nil || execution.Err() != nil {
			return result, conversionErr
		}
		// Ordinary retention ends before admission. An empty or otherwise
		// unconvertible original stays reusable, but no proof is fabricated.
		summary.ConversionUnavailable = true
		if retention != nil {
			summary.RetentionDisposition = OriginalRetainedUnconvertedV2
		}
	} else {
		summary.CompositeSelector, _, err = chainPublish(root, "folder-native-composite", native.Composite.Bytes)
		if err != nil {
			return result, err
		}
		summary.ProofSelector, _, err = chainPublish(root, "folder-native-proof", native.nativeEvidence)
		if err != nil {
			return result, err
		}
	}
	raw, err := json.Marshal(summary)
	if err != nil {
		return result, err
	}
	if _, _, err = chainPublish(root, "folder-native-transfer", raw); err != nil {
		return result, err
	}
	completed, err := k.observe(execution, j, pending.Identity, attempt, "OBSERVED", time.Now().UnixNano(), limits)
	if err != nil {
		return result, err
	}
	unfinished = false
	readback, err := k.reopen(execution, j, limits)
	if err != nil || readback.Identity != completed.Identity || readback.Disposition != "OBSERVED" || readback.Attempt != attempt || readback.Charged != charge {
		return result, errors.Join(ErrPrivateNativeConstructorV2, err)
	}
	result = PrivateRetainedNativeCallsV1{state: &privateRetainedNativeCallsV1{acquisition: s, index: index, native: native, summary: summary}}
	return result, nil
}
