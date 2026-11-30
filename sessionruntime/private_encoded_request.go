package sessionruntime

import (
	"encoding/json"
	"errors"
	"runtime"

	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/session"
)

// Historical qualification; diagnostic admission is intentionally independent
// of the encoder qualification below.
const privateB4QualifiedGoVersion = "go1.26.5"

// Go1.27.4 v2_stream.go buffers with DefaultOptionsV1, then performs exactly
// one newline-terminated Write. Source/shape tests qualify that invocation;
// this does not qualify native lifecycle or change logical accounting.
const privateB4QualifiedEncoderGoVersion = "go1.27.4"

func privateB4EncoderVersionSupported(version string) bool {
	return version == privateB4QualifiedEncoderGoVersion
}

var errPrivateB4EncoderShape = errors.New("unsupported private B4 encoding/json shape")

type privateB4EncoderSink struct {
	account       *privateB4ByteAccountV2
	maxBody       int64
	beforeReserve func(*privateB4ByteAccountV2)
	body          []byte
	lease         privateB4ByteLeaseV2
	failure       session.Failure
	calls         int
}

func (s *privateB4EncoderSink) Write(p []byte) (int, error) {
	s.calls++
	if s.calls != 1 || len(p) == 0 || p[len(p)-1] != '\n' {
		return 0, errPrivateB4EncoderShape
	}
	bodyLen := len(p) - 1
	if int64(bodyLen) > s.maxBody {
		s.failure = session.ResourceExhausted
		return 0, errPrivateB4EncoderShape
	}
	if s.beforeReserve != nil {
		s.beforeReserve(s.account)
	}
	_ = privateC15SiteC15Owner13OutboundCanonicalFrame
	lease, failure := s.account.reservePrivateB4OutboundTransport(bodyLen)
	if failure != "" {
		s.failure = failure
		return 0, errPrivateB4EncoderShape
	}
	s.lease = lease
	_ = privateC15SiteC15Copy12EncodedRequestBody
	copyLease, failure := s.account.reservePrivateB4C15(0, privateC15SiteC15Copy12EncodedRequestBody, privateB4C15Operation("copy"))
	if failure != "" {
		s.lease.release()
		s.lease = privateB4ByteLeaseV2{}
		s.failure = failure
		return 0, errPrivateB4EncoderShape
	}
	s.body = make([]byte, bodyLen)
	copy(s.body, p[:bodyLen])
	copyLease.release()
	return len(p), nil
}

func encodePrivateB4Request(message lspwire.Message, account *privateB4ByteAccountV2, limits lspwire.Limits, beforeReserve func(*privateB4ByteAccountV2)) ([]byte, privateB4ByteLeaseV2, session.Failure, error) {
	if !privateB4EncoderVersionSupported(runtime.Version()) {
		return nil, privateB4ByteLeaseV2{}, session.ResourceExhausted, errPrivateB4EncoderShape
	}
	maxBody := limits.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = lspwire.DefaultLimits().MaxBodyBytes
	}
	sink := &privateB4EncoderSink{account: account, maxBody: maxBody, beforeReserve: beforeReserve}
	err := json.NewEncoder(sink).Encode(message)
	if err != nil || sink.calls != 1 || sink.body == nil {
		sink.lease.release()
		if sink.failure == "" {
			sink.failure = session.ResourceExhausted
		}
		return nil, privateB4ByteLeaseV2{}, sink.failure, err
	}
	return sink.body, sink.lease, "", nil
}
