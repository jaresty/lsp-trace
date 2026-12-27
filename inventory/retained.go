package inventory

import ()

// RetainedInput is supplied by acquisition, not resolved from storage names or
// source URIs. These exact original bytes are saved in the run snapshot. Manifest
// must equal Evidence.Trace; shared bytes and the ordered index must match it.
// Verification establishes correspondence, not custody or semantic acceptance.
type RetainedInput struct{ Manifest, SharedContext, SharedIndex []byte }

const retainedCoverage = "Only delivered parts have been shown; unselected members and undelivered parts remain unread. Read complete root and manifest plus every claim-critical selected body and member-info; request additional sections when needed. Integrity is not reading or comprehension. Source is ANALYZED_VERSION_UNVERIFIED; authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED. Native members are retained context, not feature identity or additional assignments. Status is the original retained status: a zero-length body does not imply unavailable source. Original request transport and bound raw inputs remain explicitly available through AdditionalReading."
