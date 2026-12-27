package census

import (
	errors "errors"
	fmt "fmt"
)

type FileDisposition string

const (
	FileSelected             FileDisposition = "selected"
	FileExcluded             FileDisposition = "excluded"
	FileForbidden            FileDisposition = "forbidden"
	FileUnreadable           FileDisposition = "unreadable"
	FileUnsupported          FileDisposition = "unsupported"
	FileDocumentSymbolFailed FileDisposition = "document-symbol-failed"
	FileOmitted              FileDisposition = "omitted"
	FileIncomplete           FileDisposition = "incomplete"
)

type SymbolDisposition string

const (
	SymbolSelected          SymbolDisposition = "selected"
	SymbolUnsupported       SymbolDisposition = "unsupported"
	SymbolPreparationFailed SymbolDisposition = "preparation-failed"
	SymbolPrepareMissing    SymbolDisposition = "prepare-missing"
	SymbolNonCallable       SymbolDisposition = "non-callable"
	SymbolOmitted           SymbolDisposition = "omitted"
	SymbolIncomplete        SymbolDisposition = "incomplete"
)

type FileEntry struct {
	Ordinal     int
	Disposition FileDisposition
}

type SymbolEntry struct {
	Ordinal     int
	Disposition SymbolDisposition
}

type Accounting struct {
	FileDenominator   int
	Files             []FileEntry
	SymbolDenominator int
	Symbols           []SymbolEntry
}

func (a Accounting) Validate() error {
	if err := validateClosed(a.FileDenominator, len(a.Files), func(i int) (int, bool) {
		e := a.Files[i]
		return e.Ordinal, validFileDisposition(e.Disposition)
	}); err != nil {
		return fmt.Errorf("file accounting: %w", err)
	}
	if err := validateClosed(a.SymbolDenominator, len(a.Symbols), func(i int) (int, bool) {
		e := a.Symbols[i]
		return e.Ordinal, validSymbolDisposition(e.Disposition)
	}); err != nil {
		return fmt.Errorf("symbol accounting: %w", err)
	}
	return nil
}

func validateClosed(denominator, count int, entry func(int) (int, bool)) error {
	if denominator < 0 || count != denominator {
		return errors.New("denominator does not reconcile")
	}
	seen := make([]bool, denominator)
	for i := 0; i < count; i++ {
		ordinal, valid := entry(i)
		if !valid || ordinal < 0 || ordinal >= denominator || seen[ordinal] {
			return errors.New("invalid or duplicate terminal disposition")
		}
		seen[ordinal] = true
	}
	return nil
}

func validFileDisposition(d FileDisposition) bool {
	switch d {
	case FileSelected, FileExcluded, FileForbidden, FileUnreadable, FileUnsupported, FileDocumentSymbolFailed, FileOmitted, FileIncomplete:
		return true
	default:
		return false
	}
}

func validSymbolDisposition(d SymbolDisposition) bool {
	switch d {
	case SymbolSelected, SymbolUnsupported, SymbolPreparationFailed, SymbolPrepareMissing, SymbolNonCallable, SymbolOmitted, SymbolIncomplete:
		return true
	default:
		return false
	}
}
