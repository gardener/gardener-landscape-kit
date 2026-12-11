// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package migration

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/spf13/afero"
	"k8s.io/apimachinery/pkg/util/sets"
	"sigs.k8s.io/yaml"

	"github.com/gardener/gardener-landscape-kit/pkg/utils/files"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/version"
)

const (
	// StateFileName is the name of the migration state file within .glk/meta/.
	StateFileName = "migration-state.yaml"
)

// StateEntry records a completed migration.
type StateEntry struct {
	// Package is the fully-qualified Go package path, used as the unique migration ID.
	Package string `json:"package"`
	// CompletedAt is the time the migration completed successfully.
	CompletedAt time.Time `json:"completedAt"`
}

// State is the content of the migration state file.
type State struct {
	// CompletedMigrations lists all migrations that have been successfully executed.
	CompletedMigrations []StateEntry `json:"completedMigrations,omitempty"`
}

func stateFilePath(targetPath string) string {
	return filepath.Join(targetPath, files.GLKSystemDirName, version.MetaDirName, StateFileName)
}

// ReadState reads the migration state from .glk/meta/migration-state.yaml.
// Returns an empty State if the file does not exist.
func ReadState(targetPath string, fs afero.Afero) (*State, error) {
	path := stateFilePath(targetPath)
	exists, err := fs.Exists(path)
	if err != nil {
		return nil, fmt.Errorf("failed to check migration state file: %w", err)
	}
	if !exists {
		return &State{}, nil
	}

	data, err := fs.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read migration state file: %w", err)
	}

	var state State
	if err := yaml.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("failed to parse migration state file: %w", err)
	}
	return &state, nil
}

// WriteState writes the migration state to .glk/meta/migration-state.yaml.
func WriteState(targetPath string, fs afero.Afero, state *State) error {
	dir := filepath.Join(targetPath, files.GLKSystemDirName, version.MetaDirName)
	if err := fs.MkdirAll(dir, 0744); err != nil {
		return fmt.Errorf("failed to create migration state directory: %w", err)
	}

	data, err := yaml.Marshal(state)
	if err != nil {
		return fmt.Errorf("failed to marshal migration state: %w", err)
	}

	if err := fs.WriteFile(stateFilePath(targetPath), data, 0644); err != nil {
		return fmt.Errorf("failed to write migration state file: %w", err)
	}
	return nil
}

// MarkCompleted adds a completed entry for the given package and writes the state.
func MarkCompleted(targetPath string, fs afero.Afero, state *State, pkg string) error {
	state.CompletedMigrations = append(state.CompletedMigrations, StateEntry{
		Package:     pkg,
		CompletedAt: time.Now().UTC(),
	})
	return WriteState(targetPath, fs, state)
}

// RemoveStaleEntries removes state entries whose package paths are not in the given registered set.
func RemoveStaleEntries(state *State, registered sets.Set[string]) {
	var filtered []StateEntry
	for _, entry := range state.CompletedMigrations {
		if registered.Has(entry.Package) {
			filtered = append(filtered, entry)
		}
	}

	state.CompletedMigrations = filtered
}
