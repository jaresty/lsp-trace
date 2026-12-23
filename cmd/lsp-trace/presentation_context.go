package main

import (
	"bytes"
	"context"
	"io"
	pp "lsp-trace/internal/programcpresentation"
	"lsp-trace/internal/publication"
)

// Private, source-free synchronous observation seam. No CLI flag installs it.
type presentationObserverKey struct{}

func observePresentation(ctx context.Context, stage string) {
	if f, ok := ctx.Value(presentationObserverKey{}).(func(string)); ok {
		f(stage)
	}
}
func presentationDecision(ctx context.Context, stage string) error {
	observePresentation(ctx, stage)
	return ctx.Err()
}
func computeCLIPresentation(ctx context.Context, r pp.Request) (pp.Artifact, error) {
	observePresentation(ctx, "compute")
	a, err := pp.HandleContext(ctx, r)
	observePresentation(ctx, "computed")
	if err == nil {
		err = ctx.Err()
	}
	return a, err
}
func validateCLIPresentation(ctx context.Context, raw []byte, root *publication.Root) error {
	observePresentation(ctx, "validate")
	err := pp.ValidateJSONContext(ctx, raw, root)
	observePresentation(ctx, "validated")
	if err == nil {
		err = ctx.Err()
	}
	return err
}
func publishCLIPresentation(ctx context.Context, path string, data []byte, root *publication.Root) error {
	return publishValidatedBundleObserved(ctx, path, data, func(raw []byte) error { return validateCLIPresentation(ctx, raw, root) }, func(stage string) { observePresentation(ctx, "publication:"+stage) })
}

// The check precedes IO; cancellation cannot atomically preempt an in-flight
// write. A cancellation observed after Write still prevents successful return.
func writeCLIContext(ctx context.Context, w io.Writer, data []byte) error {
	if err := presentationDecision(ctx, "delivery"); err != nil {
		return err
	}
	n, err := w.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	observePresentation(ctx, "delivered")
	if err == nil {
		err = ctx.Err()
	}
	return err
}
func writePresentationText(ctx context.Context, w io.Writer, a pp.Artifact) error {
	var text bytes.Buffer
	if err := pp.Text(&text, a); err != nil {
		return err
	}
	return writeCLIContext(ctx, w, text.Bytes())
}
func deliverAcquisitionGrouping(ctx context.Context, r pp.Request, w io.Writer) error {
	a, err := computeCLIPresentation(ctx, r)
	if err != nil {
		return err
	}
	if err := writePresentationText(ctx, w, a); err != nil {
		return err
	}
	return presentationDecision(ctx, "success")
}
