package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
	"lsp-trace/internal/publication"
)

// configuredArtifactStore is the single normal CLI store selector. Explicit
// --config replaces provider configuration only; serialized inputs never select it.
func configuredArtifactStore(workspace string) (string, error) {
	path, err := userProfileConfigPath()
	if err != nil {
		return "", err
	}
	cfg, _, err := decodeProfileFile(path, true)
	if err != nil {
		return "", fmt.Errorf("global artifact_store configuration: %w", err)
	}
	if cfg.ArtifactStore == nil || strings.TrimSpace(*cfg.ArtifactStore) == "" || !filepath.IsAbs(*cfg.ArtifactStore) {
		return "", errors.New("user config requires an absolute artifact_store path; create and configure an ordinary existing directory explicitly")
	}
	if workspace == "" {
		workspace, err = os.Getwd()
		if err != nil {
			return "", err
		}
	}
	if err := rejectWorkspaceArtifactStore(workspace); err != nil {
		return "", err
	}
	return *cfg.ArtifactStore, nil
}

// Operational admission, retained by the caller for its actual use, not a probe.
func openConfiguredArtifactStore(workspace string) (*publication.Root, error) {
	path, err := configuredArtifactStore(workspace)
	if err != nil {
		return nil, err
	}
	root, err := publication.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	if err := root.ValidateObjectStore(); err != nil {
		return nil, errors.Join(err, root.Close())
	}
	return root, nil
}

// Workspace profile fields are not consulted by offline consumers or an explicit
// provider-config replacement. The reserved store key is nevertheless rejected.
func rejectWorkspaceArtifactStore(workspace string) error {
	path := filepath.Join(workspace, ".lsp-trace.toml")
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var fields map[string]any
	if _, err := toml.Decode(string(raw), &fields); err != nil {
		return fmt.Errorf("workspace config: %w", err)
	}
	if _, present := fields["artifact_store"]; present {
		return errors.New("workspace artifact_store is forbidden; configure artifact_store only in the normal user TOML")
	}
	return nil
}

func isUserProfileConfig(path string) bool {
	user, err := userProfileConfigPath()
	if err != nil {
		return false
	}
	a, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	b, err := filepath.EvalSymlinks(user)
	if err != nil {
		return false
	}
	a, err = filepath.Abs(a)
	if err != nil {
		return false
	}
	b, err = filepath.Abs(b)
	return err == nil && a == b
}
