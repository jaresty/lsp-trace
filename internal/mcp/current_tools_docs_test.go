package mcp

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestCurrentCanonicalToolDocumentationMatchesRegistry(t *testing.T) {
	tools := NewRegistry(false).Advertised()
	count := strconv.Itoa(len(tools))
	for _, document := range []struct {
		path   string
		marker string
	}{
		{filepath.Join("..", "..", "README.md"), "The authoritative sorted list is:"},
		{filepath.Join("..", "..", "docs", "retained-calls.md"), "canonical tools, sorted as:"},
	} {
		t.Run(filepath.Base(document.path), func(t *testing.T) {
			raw, err := os.ReadFile(document.path)
			if err != nil {
				t.Fatal(err)
			}
			text := string(raw)
			if !strings.Contains(text, "exactly "+count) {
				t.Errorf("ASSERT_CURRENT_MCP_TOOL_COUNT_DOCS: %s does not state exactly %s", document.path, count)
			}
			_, list, found := strings.Cut(text, document.marker)
			if !found {
				t.Fatalf("ASSERT_CURRENT_MCP_TOOL_LIST_DOCS: %s missing list marker", document.path)
			}
			list, _, terminated := strings.Cut(list, ".")
			if !terminated {
				t.Fatalf("ASSERT_CURRENT_MCP_TOOL_LIST_DOCS: %s missing list terminator", document.path)
			}
			matches := regexp.MustCompile("`(lsp_(?:trace|session)_v[0-9]+_[a-z0-9_]+)`").FindAllStringSubmatch(list, -1)
			got := make([]string, 0, len(matches))
			for _, match := range matches {
				got = append(got, match[1])
			}
			if want := toolNames(tools); !reflect.DeepEqual(got, want) {
				t.Errorf("ASSERT_CURRENT_MCP_TOOL_LIST_DOCS: %s\n got: %v\nwant: %v", document.path, got, want)
			}
		})
	}
}
