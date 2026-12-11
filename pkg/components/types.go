// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package components

import (
	_ "embed"
	"fmt"

	"sigs.k8s.io/yaml"
)

const (
	// DirName is the directory name where components are stored.
	DirName = "components"
	// RepoRootPrefix anchors a component directory at the repository root.
	RepoRootPrefix = "$REPO_ROOT/"
	// TargetDirPrefix anchors a component directory at the configured target directory.
	TargetDirPrefix = "$TARGET_DIR/"
	// ComponentsRootPrefix anchors a component directory under the target's components directory.
	ComponentsRootPrefix = "$COMPONENTS_ROOT/"
)

// Interface is the components interface that each component must implement.
type Interface interface {
	MetadataInterface
	// GenerateBase generates the component base dir.
	GenerateBase(Context, Options) error
	// GenerateLandscape generates the component landscape dir.
	GenerateLandscape(Context, LandscapeOptions) error
}

// MetadataInterface is the interface that each component must implement to provide metadata information.
type MetadataInterface interface {
	// GetComponentMetadata returns the component metadata.
	GetComponentMetadata() *Metadata
}

// MigrationEntry describes a single migration registered for a component.
type MigrationEntry struct {
	// MinVersion is the minimum component version (inclusive) for which the migration should run.
	MinVersion string `json:"minVersion"`
	// MaxVersion is the maximum component version (inclusive) for which the migration should run.
	MaxVersion string `json:"maxVersion"`
	// Package is the fully-qualified Go package path of the migration implementation.
	// It doubles as the unique migration ID.
	Package string `json:"package"`
}

// Metadata contains metadata information for a component.
type Metadata struct {
	// Name is the component name.
	Name string `json:"name"`
	// Directory is rooted at exactly one of RepoRootPrefix, TargetDirPrefix, or ComponentsRootPrefix.
	Directory string `json:"directory"`
	// ComponentRef is the component reference to a component in the component vector.
	ComponentRef *string `json:"componentRef,omitempty"`
	// Migrations lists the one-time migrations registered for this component.
	Migrations []MigrationEntry `json:"migrations,omitempty"`
}

// GetComponentMetadata returns the component metadata.
func (m *Metadata) GetComponentMetadata() *Metadata { return m }

// NewMetadata creates a new Metadata instance from the given YAML bytes.
func NewMetadata(yamlBytes []byte) (*Metadata, error) {
	metadata := &Metadata{}
	if err := yaml.Unmarshal(yamlBytes, metadata); err != nil {
		return nil, err
	}
	if metadata.Directory != "" {
		if _, _, err := parseComponentDirectory(metadata.Directory); err != nil {
			return nil, fmt.Errorf("invalid component directory: %w", err)
		}
	}
	return metadata, nil
}
