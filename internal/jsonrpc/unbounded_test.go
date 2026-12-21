package jsonrpc

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestValidResponseAboveFormerLimit(t *testing.T) {
	body := `{"jsonrpc":"2.0","id":1,"result":"` + strings.Repeat("x", 16<<20) + `"}`
	frame := io.MultiReader(strings.NewReader(fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))), strings.NewReader(body))
	m, raw, err := readMessageBody(bufio.NewReader(frame))
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) != len(body) || len(m.Result) != (16<<20)+2 {
		t.Fatal("valid response truncated")
	}
	for _, header := range []string{"-1", "not-a-number", "9999999999999999999999999999"} {
		if _, _, err := readMessageBody(bufio.NewReader(strings.NewReader("Content-Length: " + header + "\r\n\r\n"))); err == nil {
			t.Fatal("invalid length admitted", header)
		}
	}
}
