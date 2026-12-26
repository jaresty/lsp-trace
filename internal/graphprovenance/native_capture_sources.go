package graphprovenance

import (
	"context"
	"errors"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/source"
	"net/url"
	"os"
	"path/filepath"
)

// CaptureNativePostTraversal uses the existing acquisition capture scope and
// scoped regular-file reader without resource quotas. It assumes a trusted local
// workspace: containment and actual read bytes are retained, not an atomic
// no-follow or stable-snapshot guarantee. Export/reopen never call it. No V2
// envelope is built.
func CaptureNativePostTraversal(ctx context.Context, r acquisition.Result, workspace string) ([]Receipt, error) {
	if ctx == nil || !filepath.IsAbs(workspace) || filepath.Clean(workspace) != workspace {
		return nil, errors.New("canonical host workspace and context required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	bindings, err := censusSourceBindings(r, false)
	if err != nil {
		return nil, err
	}
	workspaceURI := (&url.URL{Scheme: "file", Path: workspace}).String()
	root, rootErr := os.OpenRoot(workspace)
	if rootErr == nil {
		defer root.Close()
	}
	out := []Receipt{}
	for _, uri := range sourceURIsV2(bindings) {
		name, status := RelativeURI(workspaceURI, uri)
		var content []byte
		if status == "" {
			switch {
			case ctx.Err() != nil:
				return nil, ctx.Err()
			case rootErr != nil:
				status = "UNREADABLE"
			default:
				content, err = source.ReadRegularInputContext(ctx, root, name)
				if err != nil {
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					status = "UNREADABLE"
					switch {
					case errors.Is(err, os.ErrNotExist):
						status = "MISSING"
					case err.Error() == "input must be a regular file":
						status = "NONREGULAR"
					}
				} else {
					status = "READABLE"
				}
			}
		}
		out = append(out, receiptV2(uri, name, PostTraversal, status, content, nil))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
