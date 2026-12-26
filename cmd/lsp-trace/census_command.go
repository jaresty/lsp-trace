package main

import (
	"errors"
	"flag"
	"io"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censusrequest"
	"lsp-trace/internal/censusresult"
	"lsp-trace/internal/publication"
)

type censusCLIResult = censusresult.Result
type censusCLIFileAccounting = censusresult.FileAccounting
type censusCLISymbolAccounting = censusresult.SymbolAccounting
type censusCLIPublicationReceipt = censusresult.PublicationReceipt
type censusFailureStage = censusresult.Stage
type censusFailureCode = censusresult.Code
type censusCLIDiagnostic = censusresult.Diagnostic

const (
	censusResultSchemaVersion     = censusresult.SchemaVersion
	censusDiagnosticSchemaVersion = censusresult.DiagnosticSchemaVersion
	censusStageSyntax             = censusresult.StageSyntax
	censusStageConfig             = censusresult.StageConfig
	censusStageDiscovery          = censusresult.StageDiscovery
	censusStageAcquisition        = censusresult.StageAcquisition
	censusStageAssembly           = censusresult.StageAssembly
	censusStagePublication        = censusresult.StagePublication
	censusStageCommitted          = censusresult.StageCommitted
	censusCodeInvalidSyntax       = censusresult.CodeInvalidSyntax
	censusCodeInvalidConfig       = censusresult.CodeInvalidConfig
	censusCodeDiscoveryFailed     = censusresult.CodeDiscoveryFailed
	censusCodeAcquisitionFailed   = censusresult.CodeAcquisitionFailed
	censusCodeAssemblyFailed      = censusresult.CodeAssemblyFailed
	censusCodePublicationFailed   = censusresult.CodePublicationFailed
	censusCodeCommittedDegraded   = censusresult.CodeCommittedDegraded
)

func buildCensusCLIResult(p censusacquisition.Projection, receipt publication.BoundFileReceipt) (censusCLIResult, error) {
	return censusresult.Build(p, censusresult.PublicationEvidence{Selector: receipt.FinalSelector, Digest: receipt.Digest, ByteLength: receipt.ByteLength, VerificationStatus: receipt.VerificationStatus, DirectorySyncStatus: receipt.DirectorySyncStatus, CloseStatus: receipt.CloseStatus})
}
func validateCensusCLIResult(r censusCLIResult) error          { return censusresult.Validate(r) }
func marshalCensusCLIResult(r censusCLIResult) ([]byte, error) { return censusresult.Marshal(r) }
func buildCensusCLIDiagnostic(stage censusFailureStage, batchOrdinal *int) (censusCLIDiagnostic, error) {
	return censusresult.NewDiagnostic(stage, batchOrdinal)
}
func marshalCensusCLIDiagnostic(d censusCLIDiagnostic) ([]byte, error) {
	return censusresult.MarshalDiagnostic(d)
}

type censusCLIOptions struct {
	InventoryDirectory                                                         string
	resolvedProfile                                                            *resolvedProfile
	FolderInvocation                                                           bool // Reserved false for retained compatibility; folder creation is retired.
	Sources, Includes, Excludes, PrunedDirectories                             []string
	Workspace, Server, Profile, ConfigPath, CatalogConfigPath, PublicationRoot string
	PrivateAcquisitionDiagnosticPath, PrivateControlFlowDiagnosticPath         string
	PrivateProviderProbePath, PrivateProviderProbeVersion                      string
	PrivateProviderProbeByteTimeNotifications                                  bool
	ServerArgs                                                                 []string
	DownDepth, UpDepth, MaxNodes, MaxBatchTargets                              int
	Timeout, RequestTimeout                                                    time.Duration
	Resume, StopAfter                                                          string
	Machine, Help, Catalog, PrivateEnumerationProjection, EnumerationPreflight bool
}
type censusStringFlags []string

func (s *censusStringFlags) String() string     { return strings.Join(*s, ",") }
func (s *censusStringFlags) Set(v string) error { *s = append(*s, v); return nil }

// parseCensusCLIOptions parses only syntax and closed preflight constraints. It
// performs no filesystem, environment, profile, session, or publication work.
func parseCensusCLIOptions(args []string) (censusCLIOptions, error) {
	clean := args
	if len(clean) > 0 && clean[0] == "census" {
		clean = clean[1:]
	}
	machineCount := censusMachineFlagCount(clean)
	o := censusCLIOptions{Sources: censusrequest.DefaultSources(), DownDepth: int(censusrequest.DefaultDownDepth), UpDepth: int(censusrequest.DefaultUpDepth)}
	fs := flag.NewFlagSet("census", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var src, inc, exc, prune, serverArgs censusStringFlags
	fs.Var(&src, "source", "workspace-relative source root")
	fs.Var(&inc, "include", "include pattern")
	fs.Var(&exc, "exclude", "exclude pattern")
	fs.Var(&prune, "prune-dir", "canonical workspace-relative slash directory path to skip during enumeration")
	fs.StringVar(&o.Workspace, "workspace", "", "workspace root for provider-free enumeration only")
	fs.StringVar(&o.Server, "server", "", "server")
	fs.Var(&serverArgs, "server-arg", "server argument")
	fs.StringVar(&o.Profile, "profile", "", "profile")
	fs.StringVar(&o.ConfigPath, "config", "", "acquisition profile configuration")
	fs.IntVar(&o.DownDepth, "down-depth", o.DownDepth, "")
	fs.IntVar(&o.UpDepth, "up-depth", o.UpDepth, "")
	fs.BoolVar(&o.Machine, "machine", false, "emit machine-readable JSON")
	fs.BoolVar(&o.EnumerationPreflight, "enumeration-preflight", false, "enumerate bounded source paths without starting a language server")
	fs.BoolVar(&o.Help, "help", false, "show census help")
	fs.BoolVar(&o.Help, "h", false, "show census help")
	// flag.FlagSet stops at the first positional argument. Move only actual
	// positionals past the flags, preserving flag values (including --server-arg).
	var flags, folders []string
	for i := 0; i < len(clean); i++ {
		arg := clean[i]
		if arg == "--" {
			folders = append(folders, clean[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			folders = append(folders, arg)
			continue
		}
		flags = append(flags, arg)
		name := strings.TrimLeft(strings.SplitN(arg, "=", 2)[0], "-")
		if f := fs.Lookup(name); f != nil && !strings.Contains(arg, "=") {
			b, isBool := f.Value.(interface{ IsBoolFlag() bool })
			if (!isBool || !b.IsBoolFlag()) && i+1 < len(clean) {
				i++
				flags = append(flags, clean[i])
			}
		}
	}
	if err := fs.Parse(append(flags, append([]string{"--"}, folders...)...)); err != nil {
		return o, errors.New("invalid census syntax")
	}
	if machineCount > 1 {
		return o, errors.New("duplicate machine flag")
	}
	if len(src) > 0 {
		o.Sources = []string(src)
	}
	o.Includes, o.Excludes, o.ServerArgs = []string(inc), []string(exc), []string(serverArgs)
	var err error
	o.PrunedDirectories, err = canonicalCensusPrunedDirectories([]string(prune))
	if err != nil {
		return o, err
	}
	enumerationControls := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "workspace" || f.Name == "enumeration-preflight" {
			enumerationControls = true
		}
	})
	if fs.NArg() == 2 && !o.Help {
		if enumerationControls {
			return o, errors.New("census SCOPE DIRECTORY cannot combine enumeration-only controls")
		}
		o.Workspace, o.InventoryDirectory = fs.Arg(0), fs.Arg(1)
	} else {
		if fs.NArg() != 0 {
			return o, errors.New("use census SCOPE DIRECTORY")
		}
		if !enumerationControls && !o.Help {
			return o, errors.New("use census SCOPE DIRECTORY")
		}
	}
	if o.InventoryDirectory == "" && !o.EnumerationPreflight && !o.Help {
		return o, errors.New("use census SCOPE DIRECTORY; standalone scope inspection uses --enumeration-preflight")
	}
	if err := validateCensusCLIOptions(o, clean); err != nil {
		return o, err
	}
	return o, nil
}
func censusFlagPresent(args []string, wanted string) bool {
	return censusNamedFlagCount(args, wanted) > 0
}

func censusNamedFlagCount(args []string, wanted string) int {
	count := 0
	for i := 0; i < len(args); i++ {
		if args[i] == "--server-arg" || args[i] == "-server-arg" {
			i++
			continue
		}
		if strings.TrimPrefix(strings.SplitN(args[i], "=", 2)[0], "--") == wanted {
			count++
		}
	}
	return count
}

func censusMachineFlagCount(args []string) int {
	count := 0
	for i := 0; i < len(args); i++ {
		if args[i] == "--server-arg" || args[i] == "-server-arg" {
			i++
			continue
		}
		if args[i] == "--machine" || strings.HasPrefix(args[i], "--machine=") {
			count++
		}
	}
	return count
}

func validateCensusCLIOptions(o censusCLIOptions, args []string) error {
	if o.Help {
		return nil
	}
	if o.EnumerationPreflight {
		if !o.Machine {
			return errors.New("enumeration preflight requires fresh machine census")
		}
		allowed := map[string]bool{"workspace": true, "source": true, "include": true, "exclude": true, "prune-dir": true, "enumeration-preflight": true, "machine": true}
		for _, arg := range args {
			if strings.HasPrefix(arg, "--") && !allowed[strings.TrimPrefix(strings.SplitN(arg, "=", 2)[0], "--")] {
				return errors.New("enumeration preflight rejects provider, publication, catalog, and acquisition controls")
			}
		}
		if o.Workspace == "" || len(o.Sources) == 0 {
			return errors.New("enumeration preflight requires workspace and source")
		}
		for _, s := range o.Sources {
			if s == "" || filepath.IsAbs(s) || !filepath.IsLocal(s) || filepath.Clean(s) != s {
				return errors.New("source must be a canonical workspace-relative path")
			}
		}
		return nil
	}
	if o.Workspace == "" || len(o.Sources) == 0 || o.InventoryDirectory == "" {
		return errors.New("scope and inventory directory are required")
	}
	for _, path := range []string{o.PrivateAcquisitionDiagnosticPath, o.PrivateControlFlowDiagnosticPath} {
		if path != "" && (!filepath.IsAbs(path) || filepath.Clean(path) != path) {
			return errors.New("invalid private diagnostic path")
		}
	}
	if o.DownDepth < 0 || o.UpDepth < 0 {
		return errors.New("census depths must be nonnegative")
	}
	for _, s := range o.Sources {
		if s == "" || filepath.IsAbs(s) || !filepath.IsLocal(s) || filepath.Clean(s) != s {
			return errors.New("source must be a canonical workspace-relative path")
		}
	}
	return nil
}

func canonicalCensusPrunedDirectories(values []string) ([]string, error) {
	out := append([]string(nil), values...)
	for _, value := range out {
		if value == "" || !utf8.ValidString(value) || strings.ContainsRune(value, 0) || strings.Contains(value, "\\") || strings.HasPrefix(value, "/") || path.IsAbs(value) || path.Clean(value) != value {
			return nil, errors.New("prune directory must be a canonical workspace-relative slash path")
		}
		parts := strings.Split(value, "/")
		for i, part := range parts {
			if part == "" || part == "." || part == ".." || i == 0 && strings.Contains(part, ":") {
				return nil, errors.New("prune directory must be a canonical workspace-relative slash path")
			}
		}
	}
	sort.Strings(out)
	minimal := out[:0]
	for _, value := range out {
		if len(minimal) > 0 && (value == minimal[len(minimal)-1] || strings.HasPrefix(value, minimal[len(minimal)-1]+"/")) {
			continue
		}
		minimal = append(minimal, value)
	}
	return minimal, nil
}
