package lspwire

import "io"

// OutboundFrame is a synchronous encoder operation over immutable frame bytes.
// Only this package can construct it. A transport can admit its complete size
// before calling Forward; it never lends the encoder an open-ended byte credit.
// Do not retain frames or their byte slices beyond the synchronous write.
type OutboundFrame struct {
	size uint64
	emit func(io.Writer) error
}

func (f OutboundFrame) Bytes() uint64 { return f.size }

// Wrap preserves a transport decorator's per-write behavior inside admission.
func (f OutboundFrame) Wrap(decorate func(io.Writer) io.Writer) OutboundFrame {
	return OutboundFrame{f.size, func(w io.Writer) error { return f.emit(decorate(w)) }}
}

// Forward delivers via the next frame-aware transport or emits the encoder's
// original writes. An opaque wrapper hiding a discovery sink reaches its raw
// Write method, which rejects the call rather than guessing a frame boundary.
func (f OutboundFrame) Forward(w io.Writer) error {
	if f.size == 0 || f.emit == nil {
		return ErrInvalidMessage
	}
	if dst, ok := w.(interface{ WriteLSPFrame(OutboundFrame) error }); ok {
		return dst.WriteLSPFrame(f)
	}
	return f.emit(w)
}
