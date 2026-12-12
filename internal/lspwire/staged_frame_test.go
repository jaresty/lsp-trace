package lspwire

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
)

func TestStrictFrameStagePrices(t *testing.T) {
	const H, F = 64, 1024
	const header = "Content-Length: 1\r\n\r\n"
	r := bytes.NewReader([]byte(header + "x"))
	var charges []PrivateDiscoveryCharge
	_, _, _, _, _, err := ReadPrivateDiscoveryFrameCapture(context.Background(), r, Limits{MaxHeaderBytes: H, MaxBodyBytes: F}, F, func(q PrivateDiscoveryCharge) error {
		charges = append(charges, q)
		if len(charges) == 2 {
			return ErrPrivateDiscoveryAdmission
		}
		return nil
	}, 1, nil, nil)
	size := uint64(len(header) + 1)
	if !errors.Is(err, ErrPrivateDiscoveryAdmission) || r.Len() != 1 || len(charges) != 2 || charges[0] != (PrivateDiscoveryCharge{Messages: 1, Retained: 2*H + 175, Work: 16*F + H + 1}) || charges[1] != (PrivateDiscoveryCharge{Retained: 2 * size, Work: 8*size + 175}) {
		t.Fatalf("strict charges=%+v unread=%d err=%v", charges, r.Len(), err)
	}
}

func TestPartitionFrameStageBoundaries(t *testing.T) {
	const H, F = 64, 1024
	const header = "Content-Length: 100\r\n\r\n"
	const A = H + 1 + 16*(H+1)
	const B = 16*100 + 8*(len(header)+100) + 175
	for _, tc := range []struct {
		name, input    string
		work, consumed int
		want           error
	}{
		{"before_header", header, A - 1, 0, ErrPrivateDiscoveryAdmission},
		{"before_body", header + "x", A + B - 1, len(header), ErrPrivateDiscoveryAdmission},
		{"near_cap", "Content-Length: 1000\r\n\r\nx", A + 16*1000 + 8*1024 + 175 - 1, 24, ErrPrivateDiscoveryAdmission},
		{"short_body", header + "x", A + B, len(header) + 1, io.ErrUnexpectedEOF},
		{"reject_byte", string(bytes.Repeat([]byte{'x'}, H+2)), A, H + 1, ErrHeaderTooLarge},
		{"malformed", "bad\n", A, 4, ErrInvalidContentLength},
		{"oversize", "Content-Length: 1024\n\n", A, 22, ErrFrameTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := bytes.NewReader([]byte(tc.input))
			left := uint64(tc.work)
			admit := func(q PrivateDiscoveryCharge) error {
				if q.Work > left {
					return ErrPrivateDiscoveryAdmission
				}
				left -= q.Work
				return nil
			}
			_, _, _, _, _, err := ReadPartitionDiscoveryFrameCapture(context.Background(), r, Limits{MaxHeaderBytes: H, MaxBodyBytes: F}, F, admit, 1, nil, nil)
			if got := len(tc.input) - r.Len(); got != tc.consumed || !errors.Is(err, tc.want) {
				t.Fatalf("consumed=%d err=%v; want consumed=%d err=%v", got, err, tc.consumed, tc.want)
			}
		})
	}
}
