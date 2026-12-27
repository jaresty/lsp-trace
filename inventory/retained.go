package inventory

import ()

// RetainedInput is supplied by acquisition, not resolved from storage names or
// source URIs. These exact original bytes are saved in the run snapshot. Manifest
// must equal Evidence.Trace; shared bytes and the ordered index must match it.
// Verification establishes correspondence, not custody or semantic acceptance.
type RetainedInput struct{ Manifest, SharedContext, SharedIndex []byte }
