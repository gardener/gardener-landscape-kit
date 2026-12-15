// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package components

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	utilscomponentvector "github.com/gardener/gardener-landscape-kit/pkg/utils/componentvector"
)

// ComponentPaths contains the resolved paths used for one component's generation.
type ComponentPaths struct {
	// OutputRoot is the on-disk origin of Directory (repository target or repository root).
	OutputRoot string
	// Directory is the complete output directory relative to OutputRoot.
	Directory string
	// RepositoryPath is the output directory relative to the repository root, suitable for Flux.
	RepositoryPath string
	// BaseReference is the relative Kustomize reference to the corresponding base directory.
	BaseReference string
}

// ResolveComponentPaths resolves filesystem and manifest paths for one component's generation.
// The registry resolves these paths and supplies them to components through scoped options.
func ResolveComponentPaths(opts RepositoryOptions, metadata *Metadata) (ComponentPaths, error) {
	directory := ""
	atRepoRoot := false
	if metadata != nil && metadata.Directory != "" {
		var err error
		directory, atRepoRoot, err = parseComponentDirectory(metadata.Directory)
		if err != nil {
			return ComponentPaths{}, fmt.Errorf("invalid component directory: %w", err)
		}
	}

	paths := ComponentPaths{
		OutputRoot:     opts.GetTargetPath(),
		Directory:      directory,
		RepositoryPath: directory,
	}
	if atRepoRoot {
		paths.OutputRoot = opts.GetRepoRoot()
	} else {
		// Both paths originate from the same repository root.
		target, err := filepath.Rel(opts.GetRepoRoot(), opts.GetTargetPath())
		if err != nil {
			return ComponentPaths{}, fmt.Errorf("resolve repository target: %w", err)
		}
		paths.RepositoryPath = path.Join(filepath.ToSlash(target), directory)
	}

	if landscape, ok := opts.(RepositoryLandscapeOptions); ok {
		base := path.Join(landscape.GetRelativeBasePath(), directory)
		if atRepoRoot {
			// Strip base.target: root-relative components live directly under baseLink.
			base = path.Join(landscape.GetBaseLink(), directory)
		}
		// Anchor both repository-relative endpoints so Rel also supports a target of ".".
		relative, err := filepath.Rel(path.Join("/", paths.RepositoryPath), path.Join("/", base))
		if err != nil {
			return ComponentPaths{}, fmt.Errorf("resolve base component reference: %w", err)
		}
		paths.BaseReference = filepath.ToSlash(relative)
	}
	return paths, nil
}

// parseComponentDirectory parses the allowlisted directory anchor and validates its relative path.
// It deliberately performs no environment expansion or template interpretation.
func parseComponentDirectory(raw string) (directory string, atRepoRoot bool, err error) {
	var relative string
	switch {
	case strings.HasPrefix(raw, RepoRootPrefix):
		relative, atRepoRoot = strings.TrimPrefix(raw, RepoRootPrefix), true
	case strings.HasPrefix(raw, TargetDirPrefix):
		relative = strings.TrimPrefix(raw, TargetDirPrefix)
	case strings.HasPrefix(raw, ComponentsRootPrefix):
		relative = strings.TrimPrefix(raw, ComponentsRootPrefix)
		directory = DirName
	default:
		return "", false, fmt.Errorf("must start with %q, %q, or %q", RepoRootPrefix, TargetDirPrefix, ComponentsRootPrefix)
	}
	if relative == "" {
		return "", false, fmt.Errorf("path after directory prefix must not be empty")
	}
	for _, segment := range strings.Split(relative, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "", false, fmt.Errorf("path %q contains an empty or traversal segment", relative)
		}
		for _, r := range segment {
			if !isValidPathRune(r) {
				return "", false, fmt.Errorf("path %q contains an invalid character", relative)
			}
		}
	}
	return path.Join(directory, relative), atRepoRoot, nil
}

func isValidPathRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-'
}

type componentOptions struct {
	RepositoryOptions

	paths ComponentPaths
}

func (o *componentOptions) GetTargetPath() string               { return o.paths.OutputRoot }
func (o *componentOptions) GetComponentTargetDirectory() string { return o.paths.Directory }
func (o *componentOptions) GetComponentRepositoryPath() string  { return o.paths.RepositoryPath }
func (o *componentOptions) GetComponentsVector(directory string) (utilscomponentvector.Interface, error) {
	vector, err := o.RepositoryOptions.GetComponentsVector("")
	if err != nil {
		return nil, err
	}
	return getComponentsVector(vector, o, directory)
}

// NewOptions scopes generation options to paths resolved by the registry.
func NewOptions(opts RepositoryOptions, paths ComponentPaths) Options {
	return &componentOptions{RepositoryOptions: opts, paths: paths}
}

type componentLandscapeOptions struct {
	*componentOptions
	LandscapeSettings
}

func (o *componentLandscapeOptions) GetRelativeBaseComponentPath() string {
	return o.paths.BaseReference
}

// NewLandscapeOptions scopes landscape options to paths resolved by the registry.
func NewLandscapeOptions(opts RepositoryLandscapeOptions, paths ComponentPaths) LandscapeOptions {
	return &componentLandscapeOptions{
		componentOptions:  &componentOptions{RepositoryOptions: opts, paths: paths},
		LandscapeSettings: opts,
	}
}
