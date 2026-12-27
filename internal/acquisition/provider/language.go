package provider

import (
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/census"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/scopejob"
	"lsp-trace/internal/source"
	"reflect"
)

func applyLanguagePolicy(policy *scopejob.LanguagePolicy, files []censusacquisition.SourceFile) error {
	if policy == nil {
		return nil
	}
	if err := policy.Validate(); err != nil {
		return err
	}
	resolved := append([]censusacquisition.SourceFile(nil), files...)
	for i := range resolved {
		f := &resolved[i]
		id, eligible, err := policy.Resolve(f.Path)
		if err != nil {
			return err
		}
		f.LanguageID = id
		if !eligible && f.Disposition == "" {
			f.Disposition = census.FileExcluded
		}
	}
	copy(files, resolved)
	return nil
}
func validateLanguagePolicy(policy *scopejob.LanguagePolicy, files []censusacquisition.SourceFile) error {
	if policy == nil {
		return nil
	}
	if err := policy.Validate(); err != nil {
		return err
	}
	for _, f := range files {
		id, eligible, err := policy.Resolve(f.Path)
		if err != nil {
			return err
		}
		if id != f.LanguageID || (f.Disposition == "" || f.Disposition == census.FileExcluded) && eligible != (f.Disposition == "") {
			return fmt.Errorf("recorded language policy mismatch for %q", f.Path)
		}
	}
	return nil
}
func validatePartialLanguagePolicy(e Evidence, inputs referenceInputs) error {
	if e.Scope.LanguagePolicy == nil || inputs.Files == nil {
		return nil
	}
	if _, err := censusacquisition.SelectedSourceFiles(e.Scope.Workspace, e.Files, censusacquisition.Filters{}); err != nil {
		return err
	}
	policyErr := validateLanguagePolicy(e.Scope.LanguagePolicy, e.Files)
	if policyErr == nil {
		return validatePartialPolicyTraffic(e)
	}
	if !reflect.DeepEqual(e.Discovery, censusacquisition.Discovery{}) || len(e.Sources) != 0 || len(e.Observations) != 0 || inputs.Request != nil || !reflect.DeepEqual(e.Execution, acquisition.MixedExecutionResult{}) {
		return fmt.Errorf("post-policy partial: %w", policyErr)
	}
	for _, f := range e.Files {
		if f.Disposition == census.FileExcluded || f.LanguageID != source.LanguageID(f.Path) {
			return fmt.Errorf("pre-policy enumeration changed")
		}
	}
	files := append([]censusacquisition.SourceFile(nil), e.Files...)
	if err := applyLanguagePolicy(e.Scope.LanguagePolicy, files); err == nil {
		return fmt.Errorf("partial policy correspondence: %w", policyErr)
	}
	return nil
}
func validatePartialPolicyTraffic(e Evidence) error {
	selected, err := censusacquisition.SelectedSourceFiles(e.Scope.Workspace, e.Files, e.Scope.Filters)
	if err != nil {
		return err
	}
	allowed := map[string]censusacquisition.SourceFile{}
	for _, f := range selected {
		allowed[f.URI] = f
	}
	for _, s := range e.Sources {
		// Returned-only sources require causal receipts, checked by validateReturnedSources.
		if s.Kind == returnedSourceKind && e.BindingVersion == ResultSourceVersion {
			continue
		}
		f, ok := allowed[s.URI]
		if !ok || s.Path != f.Path || s.LanguageID != f.LanguageID {
			return fmt.Errorf("partial policy source outside selected identity")
		}
	}
	for _, o := range e.Observations {
		if o.Phase != "discovery" {
			continue
		}
		if o.Method != "textDocument/documentSymbol" && o.Method != "textDocument/prepareCallHierarchy" {
			return fmt.Errorf("partial discovery method")
		}
		var params lsp.DocumentSymbolParams
		if err := json.Unmarshal(o.Params, &params); err != nil {
			return err
		}
		if _, ok := allowed[params.TextDocument.URI]; !ok {
			return fmt.Errorf("partial discovery outside selected sources")
		}
	}
	return nil
}
