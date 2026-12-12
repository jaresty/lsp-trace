package lspwire

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"strconv"
	"strings"

	"lsp-trace/internal/directionalraw"
)

var (
	ErrInvalidFrameCaptureLimit = errors.New("invalid frame capture limit")
	ErrFrameCaptureLimit        = errors.New("frame capture limit exceeded")
)

// ReadFrameObservation is local evidence about one complete decoded frame.
// It contains no raw bytes and does not authenticate the sender.
type ReadFrameObservation struct {
	FrameBytes  int64
	FrameSHA256 string
}

// framedReadCapture hashes only bytes consumed for this frame, not bytes that
// bufio.Reader may have prefetched from later messages. Raw retention is opt-in.
type framedReadCapture struct {
	digest    hash.Hash
	bytes     int64
	maxRaw    int64
	onRetain  func() // optional test-only notification before each raw append
	raw       []byte
	overLimit bool
}

func (c *framedReadCapture) add(p []byte) {
	_, _ = c.digest.Write(p)
	c.bytes += int64(len(p))
	if c.maxRaw <= 0 || c.overLimit {
		return
	}
	if int64(len(p)) > c.maxRaw-int64(len(c.raw)) {
		c.raw = nil
		c.overLimit = true
		return
	}
	if c.onRetain != nil {
		func() {
			defer func() { _ = recover() }()
			c.onRetain()
		}()
	}
	c.raw = append(c.raw, p...)
}

// ReadWithExactFrame returns a private, in-memory copy of the exact consumed
// header and body only for a valid frame within maxBytes. A failed or over-cap
// read returns no message, observation, or bytes; an invalid cap reads nothing.
// The cap limits retained bytes, not total reader allocation or wire resources.
// This method neither persists evidence nor attests to its producer.
// Like Read, this Reader has one consumer and may not be read concurrently.
func (r *Reader) ReadWithExactFrame(maxBytes int64) (Message, ReadFrameObservation, []byte, error) {
	if maxBytes <= 0 {
		return Message{}, ReadFrameObservation{}, nil, ErrInvalidFrameCaptureLimit
	}
	capture := &framedReadCapture{digest: sha256.New(), maxRaw: maxBytes, onRetain: r.retainEntry}
	r.frameCapture = capture
	defer func() { r.frameCapture = nil }()
	message, err := r.Read()
	if err != nil {
		return Message{}, ReadFrameObservation{}, nil, err
	}
	if capture.overLimit {
		return Message{}, ReadFrameObservation{}, nil, ErrFrameCaptureLimit
	}
	return message, ReadFrameObservation{
		FrameBytes:  capture.bytes,
		FrameSHA256: "sha256:" + hex.EncodeToString(capture.digest.Sum(nil)),
	}, append([]byte(nil), capture.raw...), nil
}

// ReadWithFrameIfWithin is an opt-in in-memory read for deferred frame
// selection. Valid over-cap frames remain decoded and observable, but return no
// raw bytes; only a valid within-cap frame returns an independent raw copy.
// The cap bounds retained raw bytes, not total reader allocation or wire work.
// It neither persists evidence nor identifies the accepted request by itself.
func (r *Reader) ReadWithFrameIfWithin(maxBytes int64) (Message, ReadFrameObservation, []byte, bool, error) {
	if maxBytes <= 0 {
		return Message{}, ReadFrameObservation{}, nil, false, ErrInvalidFrameCaptureLimit
	}
	capture := &framedReadCapture{digest: sha256.New(), maxRaw: maxBytes, onRetain: r.retainEntry}
	r.frameCapture = capture
	defer func() { r.frameCapture = nil }()
	message, err := r.Read()
	if err != nil {
		return Message{}, ReadFrameObservation{}, nil, false, err
	}
	observed := ReadFrameObservation{
		FrameBytes:  capture.bytes,
		FrameSHA256: "sha256:" + hex.EncodeToString(capture.digest.Sum(nil)),
	}
	if capture.overLimit {
		return message, observed, nil, false, nil
	}
	return message, observed, append([]byte(nil), capture.raw...), true, nil
}

// ReadWithFrame returns an observation only after a complete valid message.
// Reader has the same single-consumer ownership requirement as Read; neither
// method may be called concurrently on one Reader.
func (r *Reader) ReadWithFrame() (Message, ReadFrameObservation, error) {
	capture := &framedReadCapture{digest: sha256.New()}
	r.frameCapture = capture
	defer func() { r.frameCapture = nil }()
	message, err := r.Read()
	if err != nil {
		return Message{}, ReadFrameObservation{}, err
	}
	return message, ReadFrameObservation{
		FrameBytes:  capture.bytes,
		FrameSHA256: "sha256:" + hex.EncodeToString(capture.digest.Sum(nil)),
	}, nil
}

// ReadPrivateBoundedFrame acquires a frame without bufio read-ahead or an
// unbounded ReadString. It is opt-in; ordinary Reader semantics are unchanged.
// The source must enforce its operation-wide residual before every underlying
// read. Header rejection consumes at most headerLimit+1 bytes; body overshoot
// is rejected at the header, BEFORE body allocation/read. Limits are concrete,
// not normalized here, and the retained cap is independent of acquisition.
func ReadPrivateBoundedFrame(source io.Reader, limits Limits, maxFrame, retain int64) (Message, ReadFrameObservation, []byte, bool, error) {
	return ReadPrivateBoundedFrameObservedAtDecode(source, limits, maxFrame, retain, nil, nil, nil)
}

// ReadPrivateBoundedFrameObservedAtDecode preserves the existing Reader's wire,
// decode and retention notifications, including panic isolation, on already
// bounded memory ONLY. Native framing rejection never claims a JSON decode.
func ReadPrivateBoundedFrameObservedAtDecode(source io.Reader, limits Limits, maxFrame, retain int64, observer Observer, entry, retainEntry func()) (Message, ReadFrameObservation, []byte, bool, error) {
	fail := func(err error) (Message, ReadFrameObservation, []byte, bool, error) {
		return Message{}, ReadFrameObservation{}, nil, false, err
	}
	if source == nil || limits.MaxHeaderBytes <= 0 || limits.MaxHeaderBytes > 64<<10 || limits.MaxBodyBytes <= 0 || limits.MaxBodyBytes > 16<<20 || maxFrame <= 0 || maxFrame > (16<<20)+(64<<10) || retain < 0 || retain > maxFrame {
		return fail(ErrInvalidFrameCaptureLimit)
	}
	// A fixed hard ceiling precedes all dynamic allocation. Only admitted header
	// bytes are appended; the rejecting extra byte never expands the buffer.
	header := make([]byte, 0, int(limits.MaxHeaderBytes))
	lineStart, length := 0, int64(-1)
	var one [1]byte
	for {
		if _, err := io.ReadFull(source, one[:]); err != nil {
			return fail(err)
		}
		if int64(len(header)) >= limits.MaxHeaderBytes || int64(len(header)) >= maxFrame {
			return fail(ErrHeaderTooLarge)
		}
		header = append(header, one[0])
		if one[0] != '\n' {
			continue
		}
		line := strings.TrimRight(string(header[lineStart:]), "\r\n")
		lineStart = len(header)
		if line == "" {
			break
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			return fail(ErrInvalidContentLength)
		}
		if strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			if length >= 0 {
				return fail(ErrDuplicateContentLength)
			}
			n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
			if err != nil || n < 0 {
				return fail(ErrInvalidContentLength)
			}
			length = n
		}
	}
	if length < 0 {
		return fail(ErrMissingContentLength)
	}
	if length > limits.MaxBodyBytes || length > maxFrame-int64(len(header)) {
		return fail(ErrFrameTooLarge)
	}
	frame := make([]byte, len(header)+int(length))
	copy(frame, header)
	if _, err := io.ReadFull(source, frame[len(header):]); err != nil {
		return fail(err)
	}
	// Reuse both grammar and notification mechanisms. The legacy buffered reader
	// sees bounded memory, never the native stream; there is no second native read.
	reader := NewReaderObservedAtDecode(bytes.NewReader(frame), limits, observer, entry, retainEntry)
	if retain > 0 {
		return reader.ReadWithFrameIfWithin(retain)
	}
	message, observation, err := reader.ReadWithFrame()
	return message, observation, nil, false, err
}

// ReadPrivateDiscoveryFrame is the discovery-only admitted sibling. It never
// reparses a buffered frame, invokes the ordinary decoder, or falls back on a
// refused admission. Canonical bytes are a count, not a second serialization.
// ReadPrivateDiscoveryFrameFacts is the opt-in structural sibling. The caller
// owns and prepays its fixed returned value independently of decode success.
// Optional observations identify acquisition and decoder-return boundaries; they
// never change ordinary readers or confer pending-response acceptance.
func ReadPrivateDiscoveryFrameFacts(ctx context.Context, source io.Reader, limits Limits, maxFrame int64, admit PrivateDiscoveryAdmission, expectedID uint64, observers ...func(PrivateDiscoveryReadStage)) (Message, ReadFrameObservation, []byte, uint64, ResponseFacts, error) {
	var facts ResponseFacts
	m, o, raw, n, err := readPrivateDiscoveryFrame(ctx, source, limits, maxFrame, admit, &facts, expectedID, nil, observers...)
	return m, o, raw, n, facts, err
}

func ReadPrivateDiscoveryFrame(ctx context.Context, source io.Reader, limits Limits, maxFrame int64, admit PrivateDiscoveryAdmission) (Message, ReadFrameObservation, []byte, uint64, error) {
	return readPrivateDiscoveryFrame(ctx, source, limits, maxFrame, admit, nil, 0, nil)
}

type PrivateDiscoveryReadStage uint8

const (
	PrivateDiscoveryFrameComplete PrivateDiscoveryReadStage = iota + 1
	PrivateDiscoveryDecodeSucceeded
	PrivateDiscoveryDecodeRejected
	PrivateDiscoveryDecodeRefused
)

// ReadPrivateDiscoveryFrameCapture adds only original-body offsets to the
// dedicated admitted route. Raw bytes still have independent owned backing.
func ReadPrivateDiscoveryFrameCapture(ctx context.Context, source io.Reader, limits Limits, maxFrame int64, admit PrivateDiscoveryAdmission, expectedID uint64, span *PrivateDiscoveryErrorObjectSpan, observer func(PrivateDiscoveryReadStage)) (Message, ReadFrameObservation, []byte, uint64, ResponseFacts, error) {
	return privateDiscoveryCapture(false, ctx, source, limits, maxFrame, admit, expectedID, span, observer)
}

// ReadPartitionDiscoveryFrameCapture stages only the ordinary indexed partition reader's frame-work charge.
func ReadPartitionDiscoveryFrameCapture(ctx context.Context, source io.Reader, limits Limits, maxFrame int64, admit PrivateDiscoveryAdmission, expectedID uint64, span *PrivateDiscoveryErrorObjectSpan, observer func(PrivateDiscoveryReadStage)) (Message, ReadFrameObservation, []byte, uint64, ResponseFacts, error) {
	return privateDiscoveryCapture(true, ctx, source, limits, maxFrame, admit, expectedID, span, observer)
}

func privateDiscoveryCapture(staged bool, ctx context.Context, source io.Reader, limits Limits, maxFrame int64, admit PrivateDiscoveryAdmission, expectedID uint64, span *PrivateDiscoveryErrorObjectSpan, observer func(PrivateDiscoveryReadStage)) (Message, ReadFrameObservation, []byte, uint64, ResponseFacts, error) {
	if span != nil {
		*span = PrivateDiscoveryErrorObjectSpan{}
	}
	var facts ResponseFacts
	m, o, raw, n, err := readPrivateDiscoveryFramePriced(staged, ctx, source, limits, maxFrame, admit, &facts, expectedID, span, observer)
	return m, o, raw, n, facts, err
}

func readPrivateDiscoveryFrame(ctx context.Context, source io.Reader, limits Limits, maxFrame int64, admit PrivateDiscoveryAdmission, facts *ResponseFacts, expectedID uint64, span *PrivateDiscoveryErrorObjectSpan, observers ...func(PrivateDiscoveryReadStage)) (Message, ReadFrameObservation, []byte, uint64, error) {
	return readPrivateDiscoveryFramePriced(false, ctx, source, limits, maxFrame, admit, facts, expectedID, span, observers...)
}

// frameWork adds a per-byte charge without wrapping the admission request.
func frameWork(base, bytes, rate uint64) (uint64, bool) {
	if rate != 0 && bytes > (^uint64(0)-base)/rate {
		return 0, false
	}
	return base + bytes*rate, true
}

func readPrivateDiscoveryFramePriced(staged bool, ctx context.Context, source io.Reader, limits Limits, maxFrame int64, admit PrivateDiscoveryAdmission, facts *ResponseFacts, expectedID uint64, span *PrivateDiscoveryErrorObjectSpan, observers ...func(PrivateDiscoveryReadStage)) (Message, ReadFrameObservation, []byte, uint64, error) {
	fail := func(err error) (Message, ReadFrameObservation, []byte, uint64, error) {
		return Message{}, ReadFrameObservation{}, nil, 0, err
	}
	if source == nil || limits.MaxHeaderBytes <= 0 || limits.MaxHeaderBytes > 64<<10 || limits.MaxBodyBytes <= 0 || limits.MaxBodyBytes > 16<<20 || maxFrame <= 0 || maxFrame > (16<<20)+(64<<10) {
		return fail(ErrInvalidFrameCaptureLimit)
	}
	// A: H header + at most H disjoint line strings + one-byte reject scratch,
	// SHA256 [32], prefixed hex [71], returned hash string [71] = 2H+175.
	units := uint64(maxFrame)
	if staged { // The loop reads one reject byte before checking either bound.
		units = uint64(min(limits.MaxHeaderBytes, maxFrame)) + 1
	}
	work, ok := frameWork(uint64(limits.MaxHeaderBytes)+1, units, 16)
	if !ok {
		return fail(ErrInvalidFrameCaptureLimit)
	}
	if err := discoveryPay(ctx, admit, PrivateDiscoveryCharge{Messages: 1, Retained: 2*uint64(limits.MaxHeaderBytes) + 175, Work: work}); err != nil {
		return fail(err)
	}
	header := make([]byte, int(limits.MaxHeaderBytes))
	used, start := 0, 0
	length := int64(-1)
	lines := 0
	var one [1]byte
	for {
		if _, err := io.ReadFull(source, one[:]); err != nil {
			return fail(err)
		}
		if int64(used) >= limits.MaxHeaderBytes || int64(used) >= maxFrame {
			return fail(ErrHeaderTooLarge)
		}
		header[used] = one[0]
		used++
		if one[0] != '\n' {
			continue
		}
		line := strings.TrimRight(string(header[start:used]), "\r\n")
		start = used
		if line == "" {
			break
		}
		lines++
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			return fail(ErrInvalidContentLength)
		}
		if strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			if length >= 0 {
				return fail(ErrDuplicateContentLength)
			}
			value = strings.TrimSpace(value)
			neg := false
			i := 0
			if len(value) > 0 && (value[0] == '+' || value[0] == '-') {
				neg = value[0] == '-'
				i++
			}
			if i == len(value) {
				return fail(ErrInvalidContentLength)
			}
			var n uint64
			for ; i < len(value); i++ {
				c := value[i]
				if c < '0' || c > '9' {
					return fail(ErrInvalidContentLength)
				}
				d := uint64(c - '0')
				if n > (uint64(1<<63-1)-d)/10 {
					return fail(ErrInvalidContentLength)
				}
				n = 10*n + d
			}
			if neg && n != 0 {
				return fail(ErrInvalidContentLength)
			}
			length = int64(n)
		}
	}
	if length < 0 {
		if lines == 0 {
			return fail(ErrEmptyHeaderBlock)
		}
		return fail(ErrNonemptyHeaderMissingContentLength)
	}
	if length > limits.MaxBodyBytes || length > maxFrame-int64(used) {
		return fail(ErrFrameTooLarge)
	}
	size := used + int(length)
	// B: exact acquisition and independent returned raw, before body allocation/read.
	work, ok = frameWork(175, uint64(size), 8)
	if !ok {
		return fail(ErrInvalidFrameCaptureLimit)
	}
	if staged { // Preserve B independently; charge the entire declared body even on short reads.
		work, ok = frameWork(work, uint64(length), 16)
		if !ok {
			return fail(ErrInvalidFrameCaptureLimit)
		}
	}
	if err := discoveryPay(ctx, admit, PrivateDiscoveryCharge{Retained: 2 * uint64(size), Work: work}); err != nil {
		return fail(err)
	}
	frame := make([]byte, size)
	copy(frame, header[:used])
	if _, err := io.ReadFull(source, frame[used:]); err != nil {
		return fail(err)
	}
	observe := func(stage PrivateDiscoveryReadStage) {
		if len(observers) == 1 && observers[0] != nil {
			observers[0](stage)
		}
	}
	observe(PrivateDiscoveryFrameComplete)
	message, count, err := decodePrivateDiscoveryFactsSpan(ctx, frame[used:], admit, facts, expectedID, span)
	if span != nil && span.End > span.Start {
		span.Start += used
		span.End += used
	}
	stage := PrivateDiscoveryDecodeSucceeded
	if err != nil {
		stage = PrivateDiscoveryDecodeRejected
	}
	if errors.Is(err, ErrPrivateDiscoveryAdmission) {
		stage = PrivateDiscoveryDecodeRefused
	}
	observe(stage)
	if err != nil {
		return fail(err)
	}
	sum := sha256.Sum256(frame)
	var encoded [71]byte
	copy(encoded[:], "sha256:")
	const digits = "0123456789abcdef"
	for i, v := range sum {
		encoded[7+2*i] = digits[v>>4]
		encoded[8+2*i] = digits[v&15]
	}
	raw := make([]byte, size)
	copy(raw, frame)
	if ctx.Err() != nil {
		return fail(ErrPrivateDiscoveryAdmission)
	}
	return message, ReadFrameObservation{FrameBytes: int64(size), FrameSHA256: string(encoded[:])}, raw, count, nil
}

// WriteDirectionalReserved builds exactly one owned frame. Prefix/header are
// ephemeral encoding scratch; params is not re-marshaled. The lease allocator
// reserves BEFORE the sole retained allocation, and body aliases that frame.
func WriteDirectionalReserved(w io.Writer, id json.RawMessage, method string, params []byte, lease directionalraw.Lease, maxBodyBytes int64) (int64, ReadFrameObservation, error) {
	if !json.Valid(params) || !directionalraw.Allowed(method) {
		return 0, ReadFrameObservation{}, ErrInvalidMessage
	}
	prefix := `{"id":` + string(id) + `,"jsonrpc":"2.0","method":` + strconv.Quote(method) + `,"params":`
	bodyLen := len(prefix) + len(params) + 1
	if maxBodyBytes <= 0 {
		maxBodyBytes = DefaultLimits().MaxBodyBytes
	}
	if int64(bodyLen) > maxBodyBytes {
		return 0, ReadFrameObservation{}, ErrFrameTooLarge
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", bodyLen)
	frame, err := lease.Allocate("request-frame", len(header)+bodyLen)
	if err != nil {
		h := sha256.New()
		h.Write([]byte(header))
		h.Write([]byte(prefix))
		h.Write(params)
		h.Write([]byte{'}'})
		var sum [32]byte
		copy(sum[:], h.Sum(nil))
		lease.RefusedPrivate("request-frame", len(header)+bodyLen, sum)
		return 0, ReadFrameObservation{}, err
	}
	copy(frame, header)
	at := len(header)
	at += copy(frame[at:], prefix)
	at += copy(frame[at:], params)
	frame[at] = '}'
	var n int
	out := OutboundFrame{uint64(len(frame)), func(dst io.Writer) error {
		var writeErr error
		n, writeErr = dst.Write(frame)
		return writeErr
	}}
	err = out.Forward(w)
	if n < 0 || n > len(frame) {
		return 0, ReadFrameObservation{}, ErrInvalidMessage
	}
	if !lease.Frame("request-frame", n) {
		return 0, ReadFrameObservation{}, ErrInvalidMessage
	}
	if err == nil && n != len(frame) {
		err = io.ErrShortWrite
	}
	sum := sha256.Sum256(frame[:n])
	writtenBody := n - len(header)
	if writtenBody < 0 {
		writtenBody = 0
	}
	return int64(writtenBody), ReadFrameObservation{FrameBytes: int64(n), FrameSHA256: fmt.Sprintf("sha256:%x", sum)}, err
}

// ReadDirectionalReserved uses bounded stack header scratch, then exactly one
// Manager-reserved backing for original header+body. JSON fields are slices of
// that backing, not RawMessage unmarshal copies. Malformed/partial bytes remain
// owned until the generic terminal; ordinary Read is unchanged.
func (r *Reader) ReadDirectionalReserved(maxBytes int64, lease directionalraw.Lease) (Message, ReadFrameObservation, []byte, error) {
	var header [65536]byte
	used := 0
	length := -1
	headerLines := 0
	lineStart := 0
	retainHeader := func(cause error) (Message, ReadFrameObservation, []byte, error) {
		if used == 0 {
			return Message{}, ReadFrameObservation{}, nil, cause
		}
		raw, e := lease.Allocate("response-frame", used)
		if e != nil {
			return Message{}, ReadFrameObservation{}, nil, e
		}
		copy(raw, header[:used])
		lease.Frame("response-frame", used)
		sum := sha256.Sum256(raw)
		return Message{}, ReadFrameObservation{FrameBytes: int64(used), FrameSHA256: fmt.Sprintf("sha256:%x", sum)}, raw, cause
	}
	for {
		if used >= len(header) || int64(used) >= r.limits.MaxHeaderBytes {
			return retainHeader(ErrHeaderTooLarge)
		}
		c, err := r.r.ReadByte()
		if err != nil {
			return retainHeader(err)
		}
		header[used] = c
		used++
		if c != '\n' {
			continue
		}
		line := strings.TrimRight(string(header[lineStart:used]), "\r\n")
		lineStart = used
		if line == "" {
			break
		}
		headerLines++
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			return retainHeader(ErrInvalidContentLength)
		}
		if strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			if length >= 0 {
				return retainHeader(ErrDuplicateContentLength)
			}
			n, e := strconv.Atoi(strings.TrimSpace(value))
			if e != nil || n < 0 {
				return retainHeader(ErrInvalidContentLength)
			}
			length = n
		}
	}
	if length < 0 {
		if headerLines == 0 {
			return retainHeader(ErrEmptyHeaderBlock)
		}
		return retainHeader(ErrNonemptyHeaderMissingContentLength)
	}
	if int64(length) > r.limits.MaxBodyBytes || maxBytes <= int64(used) || int64(length) > maxBytes-int64(used) {
		return retainHeader(ErrFrameTooLarge)
	}
	frame, err := lease.Allocate("response-frame", used+length)
	if err != nil {
		return Message{}, ReadFrameObservation{}, nil, err
	}
	copy(frame, header[:used])
	n, err := io.ReadFull(r.r, frame[used:])
	raw := frame[: used+n : used+n]
	lease.Frame("response-frame", len(raw))
	sum := sha256.Sum256(raw)
	o := ReadFrameObservation{FrameBytes: int64(len(raw)), FrameSHA256: fmt.Sprintf("sha256:%x", sum)}
	if err != nil {
		return Message{}, o, raw, err
	}
	fields, err := directionalraw.Fields(frame[used:])
	if err != nil {
		return Message{}, o, raw, ErrMalformedJSON
	}
	var msg Message
	for k, v := range fields {
		switch k {
		case "jsonrpc":
			if json.Unmarshal(v, &msg.JSONRPC) != nil {
				return Message{}, o, raw, ErrInvalidMessage
			}
		case "id":
			msg.ID = v
		case "method":
			if json.Unmarshal(v, &msg.Method) != nil {
				return Message{}, o, raw, ErrInvalidMessage
			}
		case "params":
			msg.Params = v
		case "result":
			msg.Result = v
		case "error":
			var e RPCError
			ef, er := directionalraw.Fields(v)
			if er != nil {
				return Message{}, o, raw, ErrInvalidMessage
			}
			if json.Unmarshal(ef["code"], &e.Code) != nil || json.Unmarshal(ef["message"], &e.Message) != nil {
				return Message{}, o, raw, ErrInvalidMessage
			}
			e.Data = ef["data"]
			msg.Error = &e
		default:
			return Message{}, o, raw, ErrInvalidMessage
		}
	}
	if msg.JSONRPC != Version {
		return Message{}, o, raw, ErrWrongVersion
	}
	if msg.Kind() == KindInvalid {
		return Message{}, o, raw, ErrInvalidMessage
	}
	return msg, o, raw, nil
}
