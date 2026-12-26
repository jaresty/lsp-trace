package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	"lsp-trace/internal/scopejob"
)

type profileFile struct {
	ArtifactStore    *string                  `toml:"artifact_store"`
	DefaultProfile   *string                  `toml:"default_profile"`
	Profiles         map[string]serverProfile `toml:"profiles"`
	FileAssociations map[string]string        `toml:"file_associations"`
}

type serverProfile struct {
	Command     *string   `toml:"command"`
	Args        *[]string `toml:"args"`
	Environment *[]string `toml:"env"`
	LanguageIDs *[]string `toml:"language_ids"`
}

type profileFlags struct {
	ConfigPath string
	Name       string
}

type cliServerFields struct {
	Command, Args, Environment, LanguageID bool
}

type resolvedProfile struct {
	Command        string
	Args           []string
	Environment    []string
	LanguageID     string
	LanguageIDs    []string
	SecretEnvNames map[string]struct{}
}

var errProfileNotFound = errors.New("profile not found")

var exactEnvironmentReference = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)\}$`)
var environmentName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func loadRequestedProfile(workspace string, flags profileFlags) (resolvedProfile, error) {
	if flags.Name == "" {
		return resolvedProfile{}, nil
	}
	profile, err := loadProfileDeclaration(workspace, flags)
	if err != nil {
		return resolvedProfile{}, err
	}
	return resolveProfileEnvironment(flags.Name, profile)
}

// Candidate selection consumes declarations without requiring provider secrets.
func loadProfileDeclaration(workspace string, flags profileFlags) (serverProfile, error) {
	return loadProfileDeclarationLimit(workspace, flags, 0)
}
func loadProfileDeclarationLimit(workspace string, flags profileFlags, limit int64) (serverProfile, error) {
	var paths []string
	if flags.ConfigPath != "" {
		paths = []string{flags.ConfigPath}
	} else {
		if userPath, err := userProfileConfigPath(); err == nil && userPath != "" {
			paths = append(paths, userPath)
		}
		paths = append(paths, filepath.Join(workspace, ".lsp-trace.toml"))
	}
	var merged serverProfile
	found := false
	for _, path := range paths {
		file, exists, err := decodeProfileFileLimit(path, flags.ConfigPath != "", limit)
		if err != nil {
			return serverProfile{}, err
		}
		if !exists {
			continue
		}
		profile, ok := file.Profiles[flags.Name]
		if !ok {
			continue
		}
		found = true
		mergeServerProfile(&merged, profile)
	}
	if !found {
		return serverProfile{}, fmt.Errorf("%w: %q", errProfileNotFound, flags.Name)
	}
	return merged, nil
}

// loadSharedProfileConfiguration reads shared defaults independently of profile
// selection. Existing named-profile consumers keep their original behavior.
func loadSharedProfileConfiguration(workspace, explicit string) (profileFile, error) {
	paths := []string{}
	if explicit != "" {
		paths = []string{explicit}
	} else {
		if user, err := userProfileConfigPath(); err == nil && user != "" {
			paths = append(paths, user)
		}
		paths = append(paths, filepath.Join(workspace, ".lsp-trace.toml"))
	}
	merged := profileFile{Profiles: map[string]serverProfile{}, FileAssociations: map[string]string{}}
	for _, path := range paths {
		file, exists, err := decodeProfileFile(path, explicit != "")
		if err != nil {
			return profileFile{}, err
		}
		if !exists {
			continue
		}
		if file.DefaultProfile != nil {
			value := *file.DefaultProfile
			merged.DefaultProfile = &value
		}
		for name, profile := range file.Profiles {
			prior := merged.Profiles[name]
			mergeServerProfile(&prior, profile)
			merged.Profiles[name] = prior
		}
		for key, value := range file.FileAssociations {
			merged.FileAssociations[key] = value
		}
	}
	return merged, nil
}

func resolveSharedProvider(workspace string, flags profileFlags, command string) (resolvedProfile, error) {
	config, err := loadSharedProfileConfiguration(workspace, flags.ConfigPath)
	if err != nil {
		return resolvedProfile{}, err
	}
	name := flags.Name
	if name == "" && command == "" && config.DefaultProfile != nil {
		name = *config.DefaultProfile
	}
	var profile resolvedProfile
	if name != "" {
		declared, ok := config.Profiles[name]
		if !ok {
			return profile, fmt.Errorf("%w: %q", errProfileNotFound, name)
		}
		profile, err = resolveProfileEnvironment(name, declared)
		if err != nil {
			return profile, err
		}
	}
	if command != "" {
		profile.Command = command
	}
	if strings.TrimSpace(profile.Command) == "" {
		return profile, errors.New("no provider selected: set default_profile in shared TOML or supply --profile/--server")
	}
	return profile, nil
}

func userProfileConfigPath() (string, error) {
	if root := os.Getenv("XDG_CONFIG_HOME"); root != "" {
		return filepath.Join(root, "lsp-trace", "config.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	return filepath.Join(home, ".config", "lsp-trace", "config.toml"), nil
}

func decodeProfileFile(path string, required bool) (profileFile, bool, error) {
	return decodeProfileFileLimit(path, required, 0)
}
func decodeProfileFileLimit(path string, required bool, limit int64) (profileFile, bool, error) {
	var file profileFile
	var data []byte
	var err error
	if limit == 0 {
		data, err = os.ReadFile(path)
	} else {
		info, statErr := os.Stat(path)
		if statErr == nil && (!info.Mode().IsRegular() || info.Size() > limit) {
			return file, false, fmt.Errorf("config must be a regular file of at most %d bytes", limit)
		}
		var f *os.File
		f, err = os.Open(path)
		if err == nil {
			data, err = io.ReadAll(io.LimitReader(f, limit+1))
			err = errors.Join(err, f.Close())
			if int64(len(data)) > limit {
				err = fmt.Errorf("config exceeds %d bytes", limit)
			}
		}
	}
	if err != nil {
		if os.IsNotExist(err) && !required {
			return file, false, nil
		}
		return file, false, fmt.Errorf("read config %q: %w", path, err)
	}
	metadata, err := toml.Decode(string(data), &file)
	if err != nil {
		return file, false, fmt.Errorf("invalid TOML config %q: %w", path, err)
	}
	if file.ArtifactStore != nil && !isUserProfileConfig(path) {
		return file, false, fmt.Errorf("artifact_store is allowed only in the normal user TOML, not workspace or --config provider files: %s", path)
	}
	if undecoded := metadata.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, len(undecoded))
		for i, key := range undecoded {
			keys[i] = key.String()
		}
		sort.Strings(keys)
		return file, false, fmt.Errorf("unknown config field(s) in %q: %s", path, strings.Join(keys, ", "))
	}
	if _, err := scopejob.FreezeSelection([]string{"go"}, file.FileAssociations); err != nil {
		return file, false, fmt.Errorf("invalid file_associations in %q: %w", path, err)
	}
	return file, true, nil
}

func mergeServerProfile(dst *serverProfile, src serverProfile) {
	if src.Command != nil {
		dst.Command = src.Command
	}
	if src.Args != nil {
		dst.Args = src.Args
	}
	if src.Environment != nil {
		dst.Environment = src.Environment
	}
	if src.LanguageIDs != nil {
		dst.LanguageIDs = src.LanguageIDs
	}
}

func resolveProfileEnvironment(name string, profile serverProfile) (resolvedProfile, error) {
	resolved := resolvedProfile{SecretEnvNames: map[string]struct{}{}}
	if profile.Command != nil {
		resolved.Command = *profile.Command
	}
	if profile.Args != nil {
		resolved.Args = append([]string(nil), (*profile.Args)...)
	}
	if profile.LanguageIDs != nil && len(*profile.LanguageIDs) > 0 {
		policy, err := scopejob.FreezeSelection(*profile.LanguageIDs, nil)
		if err != nil {
			return resolvedProfile{}, fmt.Errorf("profile %q has invalid language_ids: %w", name, err)
		}
		resolved.LanguageID = policy.DefaultLanguage
		resolved.LanguageIDs = append([]string(nil), policy.LanguageIDs...)
	}
	if profile.Environment == nil {
		return resolved, nil
	}
	seen := map[string]struct{}{}
	for _, declaration := range *profile.Environment {
		key, reference := declaration, declaration
		if left, right, ok := strings.Cut(declaration, "="); ok {
			key, reference = left, right
		}
		if !environmentName.MatchString(key) {
			return resolvedProfile{}, fmt.Errorf("profile %q has invalid environment name %q", name, key)
		}
		match := exactEnvironmentReference.FindStringSubmatch(reference)
		variable := reference
		if len(match) == 2 {
			variable = match[1]
		} else if reference != key {
			return resolvedProfile{}, fmt.Errorf("profile %q environment %q must be a variable name or exact ${VAR} reference", name, declaration)
		}
		if _, duplicate := seen[key]; duplicate {
			return resolvedProfile{}, fmt.Errorf("profile %q has duplicate environment name %q", name, key)
		}
		value, ok := os.LookupEnv(variable)
		if !ok {
			return resolvedProfile{}, fmt.Errorf("profile %q requires missing environment variable %q", name, variable)
		}
		seen[key] = struct{}{}
		resolved.SecretEnvNames[key] = struct{}{}
		resolved.Environment = append(resolved.Environment, key+"="+value)
	}
	return resolved, nil
}

func applyIncomingProfile(c *config, flags profileFlags, explicit cliServerFields) error {
	profile, err := loadRequestedProfile(c.workspace, flags)
	if err != nil {
		return err
	}
	if flags.Name == "" {
		return nil
	}
	if !explicit.Command {
		c.command = profile.Command
	}
	if !explicit.Args {
		c.args = append(c.args[:0], profile.Args...)
	}
	if !explicit.Environment {
		c.env = append(c.env[:0], profile.Environment...)
	}
	if !explicit.LanguageID {
		c.languageID = profile.LanguageID
	}
	return nil
}

func applySliceProfile(c *sliceConfig, flags profileFlags, explicit cliServerFields) error {
	profile, err := loadRequestedProfile(c.workspace, flags)
	if err != nil {
		return err
	}
	if flags.Name == "" {
		return nil
	}
	if !explicit.Command {
		c.command = profile.Command
	}
	if !explicit.Args {
		c.args = append(c.args[:0], profile.Args...)
	}
	if !explicit.Environment {
		c.env = append(c.env[:0], profile.Environment...)
	}
	if !explicit.LanguageID {
		c.languageID = profile.LanguageID
	}
	return nil
}

func effectiveEnvironmentNames(groups ...[]string) []string {
	set := map[string]struct{}{}
	for _, group := range groups {
		for _, declaration := range group {
			name, _, _ := strings.Cut(declaration, "=")
			if name != "" {
				set[name] = struct{}{}
			}
		}
	}
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func recordedServerEnvironment(environment map[string]string) map[string]string {
	if len(environment) == 0 {
		return nil
	}
	result := make(map[string]string, len(environment))
	for name := range environment {
		result[name] = "${" + name + "}"
	}
	return result
}

func explicitServerFields(fs *flag.FlagSet) cliServerFields {
	var fields cliServerFields
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "server":
			fields.Command = true
		case "server-arg":
			fields.Args = true
		case "server-env":
			fields.Environment = true
		case "language-id":
			fields.LanguageID = true
		}
	})
	return fields
}
