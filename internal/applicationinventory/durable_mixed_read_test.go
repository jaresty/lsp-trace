//go:build darwin || linux

package applicationinventory

import "testing"

func TestMixedReservedReadDeadline(t *testing.T) {
	for _, expire := range []string{"during read", "during confirmation", "never"} {
		t.Run(expire, func(t *testing.T) {
			live := true
			confirmed := 0
			data, err := finishReservedMixedRead(func() ([]byte, error) { live = expire != "during read"; return []byte("last page"), nil }, func() bool { return live }, func() error { confirmed++; live = expire != "during confirmation"; return nil })
			if (expire == "during read") != (confirmed == 0) || (expire == "never") != (err == nil) || (expire == "never") != (string(data) == "last page") || (err != nil && data != nil) {
				t.Fatalf("confirmed=%d data=%q err=%v", confirmed, data, err)
			}
		})
	}
}
