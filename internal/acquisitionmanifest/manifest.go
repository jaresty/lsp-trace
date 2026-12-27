package acquisitionmanifest

import (
	operation "lsp-trace/internal/operation"
)

const (
	Slice           operation.Name = "slice_v2"
	Incoming        operation.Name = "incoming_v2"
	SliceV3         operation.Name = "slice_v3"
	IncomingV3      operation.Name = "incoming_v3"
	ManifestVersion                = "lsp-trace.seed-manifest.v2"
	MaxInputBytes                  = 256 << 10
)
