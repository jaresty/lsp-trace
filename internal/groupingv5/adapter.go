package groupingv5

import (
	"crypto/sha256"
	"fmt"
	sg "lsp-trace/internal/structuralgrouping"
	wa "lsp-trace/internal/workspaceacquisition"
)

// NativeGrouping is a derived view of one freshly admitted native record.
// Neither the view nor its correspondence grants source-selection authority.
type NativeGrouping struct {
	Record         []byte
	RecordSHA256   string
	Input          sg.MixedGroupingInput
	Correspondence []NativeEndpointCorrespondence
}
type NativeEndpointCorrespondence struct {
	Namespace    wa.Namespace
	EndpointID   string
	NativeNodeID string
}

func rawDigest(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }
