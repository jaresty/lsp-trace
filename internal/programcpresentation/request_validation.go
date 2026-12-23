package programcpresentation

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
)

// ValidateForRequest admits the artifact itself, then independently computes the
// expected view from the caller's original input. A self-consistent substituted
// evidence/result pair is not a substitute for this request binding. Validation
// never rewrites the bytes that the transport will deliver.
func ValidateForRequest(ctx context.Context, raw []byte, r Request) error {
	if err := ValidateJSONContext(ctx, raw, r.ArtifactStore); err != nil {
		return err
	}
	expected, err := HandleContext(ctx, r)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	canonical, err := json.Marshal(expected)
	if err != nil {
		return err
	}
	if expected.mixed != nil {
		var actual, want MixedArtifact
		if err := json.Unmarshal(raw, &actual); err != nil {
			return err
		}
		if err := json.Unmarshal(canonical, &want); err != nil {
			return err
		}
		if !reflect.DeepEqual(actual, want) {
			return fmt.Errorf("presentation does not match original request evidence and parameters")
		}
	} else {
		var actual, want Artifact
		if err := json.Unmarshal(raw, &actual); err != nil {
			return err
		}
		if err := json.Unmarshal(canonical, &want); err != nil {
			return err
		}
		if !reflect.DeepEqual(actual, want) {
			return fmt.Errorf("presentation does not match original request evidence and parameters")
		}
	}
	return ctx.Err()
}
