package census

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/publication"
)

const RestartVersion = "lsp-trace.census-restart.v1"
const RestartSidecar = "restart.json"
const restartSnapshotPrefix = "census-restart-snapshot-"
const restartReservationPrefix = "census-restart-reservation-"
const restartReceiptPrefix = "census-restart-receipt-"

// RestartPredecessor carries only strictly validated historical evidence. Raw is
// retained exactly, not normalized into a different snapshot.
type RestartPredecessor struct {
	Raw        []byte
	Snapshot   Reference
	Token      string
	Inspection CaptureInspection
}

type RestartIntent struct {
	Version          string
	Request          string
	Destination      string
	Previous         Reference
	Mode             string
	ProviderSelector string
	Scope            provider.Scope
	Plan             *provider.CapturePlan
}

type RestartReservation struct {
	Version             string
	Intent              RestartIntent
	Execution           string
	Invocation          provider.CaptureInvocation
	PreviousOutcome     string
	PreviousInvocation  string
	SelectionComparison string
	SourceComparison    string
	BudgetQualification string
}

type RestartPointer struct {
	Version     string
	Store       string
	Request     string
	Reservation Reference
}

type RestartReceipt struct {
	Version             string
	Request             string
	Reservation         Reference
	Terminal            Reference
	Evidence            *Reference
	Outcome             string
	EvidenceStatus      string
	PreviousOutcome     string
	PreviousInvocation  string
	SelectionComparison string
	SourceComparison    string
	BudgetQualification string
}

type RestartRecovery struct {
	Status        string
	Receipt       *RestartReceipt
	Qualification string
}

func restartCanonical(raw []byte, v any) error {
	if err := decode(raw, v); err != nil {
		return err
	}
	canonical, err := json.Marshal(v)
	var compact bytes.Buffer
	if err != nil || json.Compact(&compact, raw) != nil || !bytes.Equal(compact.Bytes(), canonical) {
		return ErrInvalid
	}
	return nil
}

func CaptureSnapshotToken(raw []byte) string {
	b, _ := json.Marshal(identity(raw))
	return base64.RawURLEncoding.EncodeToString(b)
}
func restartToken(token string) (Reference, error) {
	var ref Reference
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || restartCanonical(raw, &ref) != nil || !ref.Valid() || base64.RawURLEncoding.EncodeToString(raw) != token {
		return ref, ErrInvalid
	}
	return ref, nil
}
func restartRead(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrInvalid
	}
	return os.ReadFile(path)
}

// Validation of a retained snapshot is entirely evidence-only, including strict
// capture-v3 correspondence. It does not resolve current workspace or Git state.
func restartManifest(ctx context.Context, raw []byte, d Dependencies) (CaptureInspection, error) {
	var m CaptureManifest
	if err := restartCanonical(raw, &m); err != nil {
		return CaptureInspection{}, err
	}
	if m.Version != CaptureVersion || m.Qualification != CaptureQualification {
		return CaptureInspection{}, ErrInvalid
	}
	v := CaptureInspection{Manifest: m, SourceVerification: "DEFERRED", ConsumerReadiness: "NOT_EVALUATED / NOT_ADMITTED"}
	switch m.Status {
	case "acquiring":
		if m.Evidence != nil || m.Failure != "" {
			return v, ErrInvalid
		}
	case "completed":
		if m.Evidence == nil || m.Failure != "" {
			return v, ErrInvalid
		}
	case "failed", "canceled":
		if m.Failure == "" {
			return v, ErrInvalid
		}
	default:
		return v, ErrInvalid
	}
	if m.Evidence != nil {
		checked, err := InspectCaptureReference(ctx, *m.Evidence, d)
		if err != nil {
			return v, err
		}
		if !reflect.DeepEqual(checked.Manifest, m) {
			return v, ErrInvalid
		}
		v = checked
	}
	return v, nil
}
func ReadRestartPredecessor(ctx context.Context, path, token string, d Dependencies) (RestartPredecessor, error) {
	var p RestartPredecessor
	raw, err := restartRead(path)
	if err != nil {
		return p, err
	}
	ref, err := restartToken(token)
	if err != nil || ref != identity(raw) {
		return p, errors.New("restart: predecessor snapshot mismatch")
	}
	v, err := restartManifest(ctx, raw, d)
	if err != nil {
		return p, err
	}
	return RestartPredecessor{raw, ref, token, v}, nil
}

func RestartRequestName(request string) (string, error) {
	if strings.TrimSpace(request) != request || request == "" {
		return "", ErrInvalid
	}
	return "census-restart-request-" + identity([]byte(request)).ID + ".json", nil
}
func RestartRequestPath(root *publication.Root, request string) (string, error) {
	name, err := RestartRequestName(request)
	if err != nil || root == nil {
		return "", ErrInvalid
	}
	return filepath.Join(root.Path(), name), nil
}

// RestartExecutionBinding is a caller label, not a managed session claim. It
// hashes intent before reservation, with the new ID absent, so no hash cycle exists.
func RestartExecutionBinding(intent RestartIntent) (string, error) {
	if intent.Version != RestartVersion || !intent.Previous.Valid() || !filepath.IsAbs(intent.Destination) || filepath.Clean(intent.Destination) != intent.Destination || intent.ProviderSelector == "" {
		return "", ErrInvalid
	}
	if _, err := RestartRequestName(intent.Request); err != nil {
		return "", err
	}
	if intent.Mode != "same-selection" && intent.Mode != "explicit-fresh" {
		return "", ErrInvalid
	}
	intent.Scope.Context.ID = ""
	raw, err := json.Marshal(intent)
	if err != nil {
		return "", err
	}
	return "restart:" + identity(raw).ID, nil
}

func restartComparisons(old *provider.CaptureInvocation, next provider.CaptureInvocation) (string, string) {
	if old == nil {
		return "UNAVAILABLE", "UNAVAILABLE"
	}
	a, b := old.Scope, next.Scope
	a.Context, b.Context = provider.Scope{}.Context, provider.Scope{}.Context
	selection := "DIFFERENT"
	if reflect.DeepEqual(a, b) && reflect.DeepEqual(old.Plan, next.Plan) && reflect.DeepEqual(old.Files, next.Files) {
		selection = "SAME"
	}
	source := "DIFFERENT"
	if reflect.DeepEqual(old.GitBefore, next.GitBefore) && reflect.DeepEqual(old.Sources, next.Sources) {
		source = "SAME"
	}
	return selection, source
}
func restartReservation(p RestartPredecessor, intent RestartIntent, invocation provider.CaptureInvocation) (RestartReservation, error) {
	r := RestartReservation{Version: RestartVersion, Intent: intent, Invocation: invocation, PreviousOutcome: p.Inspection.Manifest.Status, PreviousInvocation: "AVAILABLE", BudgetQualification: "Fresh request budgets only; previous consumption UNKNOWN; no cumulative or reset claim."}
	id, err := RestartExecutionBinding(intent)
	if err != nil {
		return r, err
	}
	r.Execution = id
	if intent.Previous != p.Snapshot || invocation.Scope.Context.ID != id {
		return r, ErrInvalid
	}
	if err := provider.ValidatePreparedCaptureInvocation(invocation); err != nil {
		return r, errors.Join(ErrInvalid, err)
	}
	wantScope := intent.Scope
	wantScope.Context.ID = id
	if intent.Plan != nil {
		wantScope.DownDepth, wantScope.UpDepth = intent.Plan.DownDepth, intent.Plan.UpDepth
		wantScope.ExplorationRoots = append([]string(nil), intent.Plan.ExplorationRoots...)
	}
	if !reflect.DeepEqual(wantScope, invocation.Scope) || !reflect.DeepEqual(intent.Plan, invocation.Plan) {
		return r, ErrInvalid
	}
	if p.Inspection.Manifest.Status == "acquiring" {
		r.PreviousOutcome = "UNKNOWN"
	}
	if p.Inspection.Invocation == nil {
		r.PreviousInvocation = "UNAVAILABLE"
	}
	r.SelectionComparison, r.SourceComparison = restartComparisons(p.Inspection.Invocation, invocation)
	if intent.Mode == "same-selection" && (r.SelectionComparison != "SAME" || r.SourceComparison != "SAME") {
		return r, errors.New("restart: same-selection requires exact original invocation selection and Git/source pins; explicit fresh scope required")
	}
	return r, nil
}

// ReserveRestart MUST be called under the host's exclusive store-request and
// destination guards. The existing publisher deliberately does not distinguish
// creation from identical reuse; serialized absence admission here does. A stale
// guard is never taken over. Any error after publication requires recovery.
func ReserveRestart(ctx context.Context, d Dependencies, p RestartPredecessor, intent RestartIntent, invocation provider.CaptureInvocation) (RestartPointer, error) {
	var pointer RestartPointer
	if err := d.Validate(); err != nil {
		return pointer, err
	}
	name, err := RestartRequestName(intent.Request)
	if err != nil {
		return pointer, err
	}
	if _, err = os.Lstat(filepath.Join(d.Artifacts.Path(), name)); !errors.Is(err, os.ErrNotExist) {
		return pointer, errors.New("restart: request already reserved or unavailable; no dispatch; use read-only recovery")
	}
	verified, err := restartManifest(ctx, p.Raw, d)
	if err != nil || identity(p.Raw) != p.Snapshot {
		return pointer, errors.Join(ErrInvalid, err)
	}
	p.Inspection = verified
	r, err := restartReservation(p, intent, invocation)
	if err != nil {
		return pointer, err
	}
	if _, err = publication.StoreObjectContext(ctx, d.Artifacts, restartSnapshotPrefix, p.Raw); err != nil {
		return pointer, err
	}
	raw, _ := json.Marshal(r)
	ref, err := publication.StoreObjectContext(ctx, d.Artifacts, restartReservationPrefix, raw)
	if err != nil {
		return pointer, err
	}
	pointer = RestartPointer{RestartVersion, d.Artifacts.Path(), intent.Request, ref}
	ptrRaw, _ := json.Marshal(pointer)
	// The destination pointer is published first. A crash before request publication
	// is still unknown and never grants this destination permission to launch.
	destination, err := publication.OpenRoot(intent.Destination)
	if err != nil {
		return pointer, err
	}
	_, e := publication.PublishObjectFileContext(ctx, destination, RestartSidecar, ptrRaw, func(got []byte) error {
		if !bytes.Equal(got, ptrRaw) {
			return ErrInvalid
		}
		return nil
	})
	if err = errors.Join(e, destination.Close()); err != nil {
		return pointer, err
	}
	_, err = publication.PublishObjectFileContext(ctx, d.Artifacts, name, ptrRaw, func(got []byte) error {
		if !bytes.Equal(got, ptrRaw) {
			return ErrInvalid
		}
		return nil
	})
	return pointer, err
}

func ReadRestartPointer(directory string) (RestartPointer, error) {
	var p RestartPointer
	raw, err := restartRead(filepath.Join(directory, RestartSidecar))
	if err != nil {
		return p, err
	}
	if err = restartCanonical(raw, &p); err != nil {
		return p, err
	}
	if p.Version != RestartVersion || !filepath.IsAbs(p.Store) || filepath.Clean(p.Store) != p.Store || !p.Reservation.Valid() {
		return p, ErrInvalid
	}
	if _, err = RestartRequestName(p.Request); err != nil {
		return p, err
	}
	return p, nil
}

// This disposition is private to recovery: it never authorizes publication or
// dispatch, and is returned only after validating the complete retained intent.
var errRestartRequestIncomplete = errors.New("restart: store request pointer not published")

func restartRequestAbsent(err error, name string) bool {
	missing, ok := err.(*os.PathError)
	// os.IsNotExist deliberately recognizes the native filesystem cause, not
	// an arbitrary wrapped/joined error that merely contains an absent path.
	return ok && missing.Path == name && os.IsNotExist(missing)
}

func restartLoad(ctx context.Context, directory, request string, d Dependencies) (RestartPointer, RestartReservation, error) {
	var r RestartReservation
	p, err := ReadRestartPointer(directory)
	if err != nil {
		return p, r, err
	}
	if p.Request != request || p.Store != d.Artifacts.Path() {
		return p, r, ErrInvalid
	}
	raw, err := publication.ReadObjectExactContext(ctx, d.Artifacts, restartReservationPrefix, p.Reservation)
	if err != nil {
		return p, r, err
	}
	if err = restartCanonical(raw, &r); err != nil {
		return p, r, err
	}
	if r.Version != RestartVersion || r.Intent.Request != request || r.Intent.Destination != directory {
		return p, r, ErrInvalid
	}
	old, err := publication.ReadObjectExactContext(ctx, d.Artifacts, restartSnapshotPrefix, r.Intent.Previous)
	if err != nil {
		return p, r, err
	}
	inspected, err := restartManifest(ctx, old, d)
	if err != nil {
		return p, r, err
	}
	expectedR, err := restartReservation(RestartPredecessor{Raw: old, Snapshot: r.Intent.Previous, Inspection: inspected}, r.Intent, r.Invocation)
	if err != nil || !reflect.DeepEqual(expectedR, r) {
		return p, r, errors.Join(ErrInvalid, err)
	}
	name, _ := RestartRequestName(request)
	expected, _ := json.Marshal(p)
	got, err := publication.ReadObjectFileExactContext(ctx, d.Artifacts, name, int64(len(expected)))
	if err != nil {
		// Only direct absence of this selector qualifies. Do not reinterpret a
		// missing dependency, preflight error, or joined read/close error as an
		// interrupted request publication. The exact reader rejects symlinks.
		if restartRequestAbsent(err, name) {
			return p, r, errRestartRequestIncomplete
		}
		return p, r, errors.Join(ErrInvalid, err)
	}
	if !bytes.Equal(got, expected) {
		return p, r, ErrInvalid
	}
	return p, r, nil
}

// RecoverRestart performs no publication, no admission, and no source/provider
// operation. Its receipt is identical whether published or reconstructed.
func RecoverRestart(ctx context.Context, directory, request string, d Dependencies) (RestartRecovery, error) {
	out := RestartRecovery{Status: "UNKNOWN", Qualification: "Possible provider consumption UNKNOWN; no automatic redispatch. New work requires new request, destination and authorization."}
	if ctx == nil {
		return out, ErrInvalid
	}
	if err := d.Validate(); err != nil {
		return out, err
	}
	p, r, err := restartLoad(ctx, directory, request, d)
	incomplete := errors.Is(err, errRestartRequestIncomplete)
	if err != nil && !incomplete {
		return out, err
	}
	receiptName := restartReceiptPrefix + p.Reservation.ID + ".json"
	receiptRaw, receiptErr := restartRead(filepath.Join(d.Artifacts.Path(), receiptName))
	if receiptErr != nil && !errors.Is(receiptErr, os.ErrNotExist) {
		return out, receiptErr
	}
	raw, err := restartRead(filepath.Join(directory, "capture.json"))
	if errors.Is(err, os.ErrNotExist) && errors.Is(receiptErr, os.ErrNotExist) {
		return out, nil
	}
	if incomplete {
		// Capture (including acquiring) or receipt publication cannot precede
		// the store request pointer. Never promote contradictory terminal
		// evidence, including failed/canceled, into an error-free UNKNOWN.
		return out, errors.Join(errors.New("restart: incomplete reservation conflicts with capture or receipt"), ErrInvalid, err)
	}
	if err != nil {
		return out, err
	}
	v, err := restartManifest(ctx, raw, d)
	if err != nil {
		return out, err
	}
	if v.Manifest.Status == "acquiring" {
		if receiptErr == nil {
			return out, ErrInvalid
		}
		return out, nil
	}
	if v.Invocation != nil && !reflect.DeepEqual(*v.Invocation, r.Invocation) {
		return out, errors.New("restart: terminal invocation does not match reservation")
	}
	receipt := RestartReceipt{RestartVersion, request, p.Reservation, identity(raw), v.Manifest.Evidence, v.Manifest.Status, "AVAILABLE", r.PreviousOutcome, r.PreviousInvocation, r.SelectionComparison, r.SourceComparison, r.BudgetQualification}
	if v.Invocation == nil {
		receipt.EvidenceStatus = "UNAVAILABLE"
	}
	expected, _ := json.Marshal(receipt)
	if receiptErr == nil {
		var stored RestartReceipt
		if restartCanonical(receiptRaw, &stored) != nil || !bytes.Equal(receiptRaw, expected) {
			return out, errors.New("restart: corrupt or mismatched receipt")
		}
		if _, err := publication.ReadObjectFileExactContext(ctx, d.Artifacts, receiptName, int64(len(expected))); err != nil {
			return out, err
		}
	}
	out.Status, out.Receipt = receipt.Outcome, &receipt
	return out, nil
}

// PublishRestartReceipt follows capture publication and owned transport cleanup.
// Recompute from actual retained evidence rather than trusting callback metadata.
func PublishRestartReceipt(ctx context.Context, directory, request string, d Dependencies) (RestartRecovery, error) {
	out, err := RecoverRestart(ctx, directory, request, d)
	if err != nil || out.Receipt == nil {
		return out, errors.Join(errors.New("restart: terminal evidence unavailable; recover without dispatch"), err)
	}
	raw, _ := json.Marshal(out.Receipt)
	name := restartReceiptPrefix + out.Receipt.Reservation.ID + ".json"
	_, err = publication.PublishObjectFileContext(ctx, d.Artifacts, name, raw, func(got []byte) error {
		if !bytes.Equal(raw, got) {
			return fmt.Errorf("restart: receipt differs")
		}
		return nil
	})
	return out, err
}
