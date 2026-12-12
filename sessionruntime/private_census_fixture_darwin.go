//go:build lsp_trace_document_receipt_fixture && lsp_trace_controlled_describe_fixture

package sessionruntime

import (
	"context"
	"lsp-trace/internal/publication"
	"os"
	"path/filepath"
)

func WithClaimedDocumentFixture(ctx context.Context, root *publication.Root) context.Context {
	ctx = context.WithValue(ctx, claimedDocumentKey{}, root)
	mode := os.Getenv("CENSUS_FIXTURE_PRECAS_DOCUMENT")
	if mode == "" {
		return ctx
	}
	return context.WithValue(ctx, documentVerifyHookKey{}, documentVerifyHook(func(d *censusDocumentWriter, quote uint64, pay func(uint64) error) (func(uint64) error, error) {
		switch mode {
		case "missing":
			for k, v := range d.originals {
				if len(v) > censusPageBytes {
					err := os.Remove(filepath.Join(d.root.Path(), censusPageName(k, 1)))
					if err == nil {
						println("fixture: removed original page 1 before seal verification")
					}
					return pay, err
				}
			}
		case "short":
			left := quote - 1
			return func(n uint64) error {
				if n > left {
					println("fixture: pre-CAS verification one work unit short", quote, n-left)
					return ErrPrivateDiscovery
				}
				left -= n
				return pay(n)
			}, nil
		}
		return nil, ErrPrivateDiscovery
	}))
}
