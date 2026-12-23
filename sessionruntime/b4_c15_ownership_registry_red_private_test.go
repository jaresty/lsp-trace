package sessionruntime

import (
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

type privateB4C15OperationMapping struct {
	Counts struct {
		Owner, Alias, Copy, Total int
	} `json:"counts"`
	Rows []privateB4C15MappingRow `json:"rows"`
}

// Only fields consumed by current source and functional custody assertions.
type privateB4C15MappingRow struct {
	SiteID, Class, Path, OperationKind            string
	ASTDigest, BindingFunction, AdjacencyRelation string
	AdjacencyIndex                                int
}

func TestPrivateB4C15ProductionSiteBindings(t *testing.T) {
	mapping := currentPrivateB4C15Mapping(t)
	repo := filepath.Clean(filepath.Join(packageDir(t), ".."))
	verification, err := privateC15VerifyPersistedMapping(repo, mapping, privateC15SemanticContracts, nil)
	if err != nil {
		t.Fatalf("ASSERT_C15_PERSISTED_RESOLVED_AGREEMENT: %v", err)
	}
	if len(verification.Resolved) != 41 || verification.UniqueKeys != 41 || verification.PersistedRows != 41 {
		t.Fatalf("ASSERT_C15_SEMANTIC_CURRENT41 resolved=%d keys=%d persisted=%d", len(verification.Resolved), verification.UniqueKeys, verification.PersistedRows)
	}
	t.Logf("C15 raw standalone marker uses=%d (diagnostic only; current semantic denominator=41; alias43/44 are distinguished by canonical role/call selectors)", verification.RawMarkerUses)
}

func statementIsC15Binding(stmt ast.Stmt) bool {
	a, ok := stmt.(*ast.AssignStmt)
	if !ok || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
		return false
	}
	lhs, lok := a.Lhs[0].(*ast.Ident)
	rhs, rok := a.Rhs[0].(*ast.Ident)
	return lok && rok && lhs.Name == "_" && strings.HasPrefix(rhs.Name, "privateC15Site")
}

func privateB4C15ExactBindingMatch(row privateB4C15MappingRow, path, function, relation string, index int, digest string) bool {
	return path == row.Path && function == row.BindingFunction && relation == row.AdjacencyRelation &&
		index == row.AdjacencyIndex && relation == adjacencyRelation(index) && (digest == "" || digest == row.ASTDigest)
}

func adjacencyRelation(index int) string {
	if index < 0 {
		return "before"
	}
	if index > 0 {
		return "after"
	}
	return "self"
}

func astDigest(fset *token.FileSet, source []byte, n ast.Node) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(normalizedNodeSource(fset, source, n))))
}

func normalizedNodeSource(fset *token.FileSet, source []byte, n ast.Node) string {
	file := fset.File(n.Pos())
	start, end := file.Offset(n.Pos()), file.Offset(n.End())
	return strings.ToLower(regexp.MustCompile(`\s+`).ReplaceAllString(string(source[start:end]), ""))
}

func enclosingFunction(file *ast.File, pos token.Pos) string {
	name := "<package>"
	ast.Inspect(file, func(n ast.Node) bool {
		if fn, ok := n.(*ast.FuncDecl); ok && fn.Pos() <= pos && pos <= fn.End() {
			name = fn.Name.Name
		}
		return true
	})
	return name
}

func privateB4C15ConstName(site string) string {
	parts := regexp.MustCompile(`[A-Za-z0-9]+`).FindAllString(site, -1)
	var b strings.Builder
	b.WriteString("privateC15Site")
	for _, part := range parts {
		b.WriteString(strings.ToUpper(part[:1]))
		b.WriteString(part[1:])
	}
	return b.String()
}

func packageDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return wd
}

func TestPrivateB4C15MappingOrderIsDeterministic(t *testing.T) {
	mapping := currentPrivateB4C15Mapping(t)
	seen := map[string]bool{}
	classes := map[string]int{}
	for _, row := range mapping.Rows {
		if seen[row.SiteID] {
			t.Fatalf("ASSERT_C15_DUPLICATE_MAPPING_ID %s", row.SiteID)
		}
		seen[row.SiteID] = true
		classes[row.Class]++
	}
	keys := make([]string, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if classes["owner"] != 13 || classes["alias"] != 7 || classes["copy"] != 21 || len(keys) != 41 {
		t.Fatalf("ASSERT_C15_MAPPING_CLASS_COUNTS classes=%v keys=%d", classes, len(keys))
	}
}
