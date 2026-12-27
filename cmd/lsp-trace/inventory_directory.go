package main

import (
	"fmt"
	"os"
	"path/filepath"
)

type inventoryDirectory struct{ Directory, Snapshot string }

// Thin mapping only. The existing writer guard resolves snapshot aliases and
// owns admission; operational callers own the globally configured object store.
func resolveInventoryDirectory(path string) (inventoryDirectory, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return inventoryDirectory{}, err
	}
	absolute, err = filepath.EvalSymlinks(absolute)
	if err != nil {
		return inventoryDirectory{}, err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return inventoryDirectory{}, err
	}
	if !info.IsDir() {
		return inventoryDirectory{}, fmt.Errorf("inventory requires a directory")
	}
	layout := inventoryDirectory{absolute, filepath.Join(absolute, "inventory.json")}
	for _, path := range []string{layout.Snapshot} {
		info, err := os.Stat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return inventoryDirectory{}, err
		}
		if !info.Mode().IsRegular() {
			return inventoryDirectory{}, fmt.Errorf("inventory layout member must be a regular file: %s", path)
		}
	}
	return layout, nil
}

// Exclusive ordinary creation; never adopt or clean up an existing destination.
func createInventoryDirectory(path string) (inventoryDirectory, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return inventoryDirectory{}, err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(absolute))
	if err != nil {
		return inventoryDirectory{}, err
	}
	absolute = filepath.Join(parent, filepath.Base(absolute))
	if err := os.Mkdir(absolute, 0755); err != nil {
		return inventoryDirectory{}, err
	}
	layout, err := resolveInventoryDirectory(absolute)
	if err != nil {
		return inventoryDirectory{}, fmt.Errorf("inventory NOT_READY retained at %s: %w", absolute, err)
	}
	return layout, nil
}
