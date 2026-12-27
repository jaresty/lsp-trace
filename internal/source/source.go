package source

import (
	filepath "path/filepath"
	strings "strings"
)

func LanguageID(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return "go"
	case ".ts":
		return "typescript"
	case ".tsx":
		return "typescriptreact"
	case ".js":
		return "javascript"
	case ".jsx":
		return "javascriptreact"
	case ".cs":
		return "csharp"
	case ".ex", ".exs":
		return "elixir"
	case ".py":
		return "python"
	case ".rs":
		return "rust"
	default:
		return ""
	}
}
