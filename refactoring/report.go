package refactoring

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"

	"lsp-trace/census"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/structure"
)

func reportBytes(r Report) []byte { raw, _ := json.Marshal(r); return raw }
func reportRevision(r Report) sourceobject.Identity {
	r.Revision = sourceobject.Identity{}
	raw := reportBytes(r)
	return sourceobject.Identity{Digest: "sha256:" + triageDigest(raw), ByteLength: uint64(len(raw))}
}
func sealReport(r *Report) { r.Revision = reportRevision(*r) }

// ValidateReport verifies report-content binding only, not source authenticity.
// Fresh source use must call RevalidateReport and the shared source reader.
func ValidateReport(r Report) error {
	if !r.Census.Valid() || r.Revision.ByteLength == 0 || r.Version != Version || r.Policy != Policy || r.CandidateSelection != CandidateSelection || r.Qualification != Qualification || r.Authority != 0 || r.Accepted || r.Completeness != "UNKNOWN" || r.Absence != "PROHIBITED" || r.SourceCeiling != "ANALYZED_VERSION_UNVERIFIED" || r.Direction != "incoming" && r.Direction != "outgoing" || r.PairCount != len(r.Pairs) || r.EligibleCount != len(r.Candidates) || r.Revision != reportRevision(r) {
		return fmt.Errorf("%w: incompatible report version, policy or digest/length binding (v2 required; no migration)", ErrInvalid)
	}
	switch r.CensusStatus {
	case "completed", "failed", "canceled":
	default:
		return fmt.Errorf("%w: invalid capture terminal status", ErrInvalid)
	}
	if r.Scope != "ALL_ELIGIBLE_PAIRS" && r.Scope != "CROSS_COMMUNITY" {
		return ErrInvalid
	}
	return nil
}
func DecodeReport(raw []byte) (Report, error) {
	var r Report
	if err := triageStrict(raw, &r); err != nil {
		return r, fmt.Errorf("refactoring report: strict decoding: %w", err)
	}
	if err := reportRequiredFields(raw, reflect.TypeOf(r)); err != nil {
		return r, err
	}
	if err := ValidateReport(r); err != nil {
		return r, err
	}
	// Formatting and object-key order do not change the canonical typed report.
	// Retained payload bytes are bound by the exact capture reference, never parsed
	// and rewritten here. Triage separately retains the original report bytes,
	// including explicit optional nulls, for report-content presentation.
	return r, nil
}

// Required interpreted values cannot disappear into Go zero values. Optional
// pointer nulls and nil collections remain representable; opaque byte payloads
// are not decoded or normalized by this schema check.
func reportRequiredFields(raw []byte, typ reflect.Type) error {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		switch typ.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface:
			return nil
		}
		return fmt.Errorf("%w: null required report value", ErrInvalid)
	}
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	switch typ.Kind() {
	case reflect.Struct:
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return err
		}
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			if field.PkgPath != "" {
				continue
			}
			tag := strings.Split(field.Tag.Get("json"), ",")
			name := tag[0]
			if name == "-" {
				continue
			}
			if name == "" {
				name = field.Name
			}
			optional := false
			for _, option := range tag[1:] {
				optional = optional || option == "omitempty"
			}
			value, exists := fields[name]
			if !exists {
				if optional {
					continue
				}
				return fmt.Errorf("%w: missing required report field %s", ErrInvalid, name)
			}
			if err := reportRequiredFields(value, field.Type); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		if typ.Elem().Kind() == reflect.Uint8 {
			return nil
		}
		var values []json.RawMessage
		if err := json.Unmarshal(raw, &values); err != nil {
			return err
		}
		for _, value := range values {
			if err := reportRequiredFields(value, typ.Elem()); err != nil {
				return err
			}
		}
	}
	return nil
}

func ReadReport(ctx context.Context, path string) (Report, error) {
	if ctx == nil {
		return Report{}, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return Report{}, err
	}
	if !info.Mode().IsRegular() {
		return Report{}, ErrInvalid
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Report{}, err
	}
	r, err := DecodeReport(raw)
	if err != nil {
		return Report{}, err
	}
	return r, ctx.Err()
}
func RevalidateReport(ctx context.Context, expected Report, deps census.Dependencies) error {
	if ctx == nil {
		return ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ValidateReport(expected); err != nil {
		return err
	}
	actual, err := Analyze(ctx, expected.Census, expected.Direction, expected.Structure, deps)
	if err != nil {
		return err
	}
	if !bytes.Equal(reportBytes(actual), reportBytes(expected)) {
		for _, excluded := range actual.Excluded {
			for _, occurrence := range excluded.Occurrences {
				if occurrence.SourceResolution == "unavailable" {
					return fmt.Errorf("%w: committed source unavailable: %v", ErrInvalid, occurrence.Limitations)
				}
			}
		}
		return fmt.Errorf("%w: report differs from fresh exact-reference projection", ErrInvalid)
	}
	return ctx.Err()
}

// DecodeStructureCapture enforces the same strict wire conventions as reports;
// Analyze additionally requires exact-capture community context and recomputation.
func DecodeStructureCapture(raw []byte) (structure.CaptureResult, error) {
	var r structure.CaptureResult
	if err := triageStrict(raw, &r); err != nil {
		return r, err
	}
	if r.Version != structure.CaptureVersion || r.Request.Mode != structure.CaptureCommunities {
		return r, fmt.Errorf("%w: capture-community structure required; legacy input refused", ErrInvalid)
	}
	return r, nil
}

// ReadOccurrence only selects reported candidates/neighbors. The shared reader
// infers selected/support role from freshly verified capture evidence, not flags.
func ReadOccurrence(ctx context.Context, r Report, deps census.Dependencies, token, after string, size int) (census.CaptureReadingPage, error) {
	if token == "" {
		return census.CaptureReadingPage{}, fmt.Errorf("%w: explicit occurrence required", ErrInvalid)
	}
	if err := RevalidateReport(ctx, r, deps); err != nil {
		return census.CaptureReadingPage{}, err
	}
	found := false
	for _, c := range r.Candidates {
		for _, s := range append([]Symbol{c.Symbol}, c.Neighbors...) {
			for _, o := range s.Occurrences {
				if o.Occurrence == token {
					found = true
				}
			}
		}
	}
	if !found {
		return census.CaptureReadingPage{}, fmt.Errorf("%w: occurrence is not a reported candidate or neighbor", ErrInvalid)
	}
	selection := &census.CaptureReadingSelection{Mode: "symbol", Symbol: token}
	return census.ReadCaptureReadingReference(ctx, r.Census, deps, census.CaptureReadingRequest{Selection: selection, After: after, Size: size, ConsumerRevision: &r.Revision})
}
