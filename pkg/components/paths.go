// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package components

import (
	"fmt"
	"path"
	"path/filepath"

	utilscomponentvector "github.com/gardener/gardener-landscape-kit/pkg/utils/componentvector"
)

// ComponentDirectory describes an effective output directory before repository targets are applied.
type ComponentDirectory struct {
	Path             string
	AtRepositoryRoot bool
}

// ResolveComponentDirectory applies a components/-relative override to a component's default directory.
// Configuration validation must run before calling this function with user-provided overrides.
func ResolveComponentDirectory(metadata *Metadata, override string) ComponentDirectory {
	directory := ComponentDirectory{Path: metadata.Directory, AtRepositoryRoot: metadata.DirectoryAtRepositoryRoot}
	if override != "" {
		directory.Path = path.Join(DirName, override)
		directory.AtRepositoryRoot = false
	}
	if directory.Path != "" {
		directory.Path = path.Clean(directory.Path)
	}
	return directory
}

// RepositoryPath returns the directory's path within a repository with the given target.
func (d ComponentDirectory) RepositoryPath(target string) string {
	if d.AtRepositoryRoot {
		return d.Path
	}
	return path.Join(target, d.Path)
}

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

// ResolveComponentPaths resolves filesystem and manifest paths for the current generation.
// The registry retains the result and supplies it to components through scoped options.
func ResolveComponentPaths(opts RepositoryOptions, directory ComponentDirectory) (ComponentPaths, error) {
	paths := ComponentPaths{OutputRoot: opts.GetTargetPath(), Directory: directory.Path}
	if directory.AtRepositoryRoot {
		paths.OutputRoot = opts.GetRepoRoot()
	}
	// Both paths originate from the same repository root.
	target, err := filepath.Rel(opts.GetRepoRoot(), opts.GetTargetPath())
	if err != nil {
		return ComponentPaths{}, fmt.Errorf("resolve repository target: %w", err)
	}
	paths.RepositoryPath = directory.RepositoryPath(filepath.ToSlash(target))
	if landscape, ok := opts.(RepositoryLandscapeOptions); ok {
		base := path.Join(landscape.GetRelativeBasePath(), directory.Path)
		if directory.AtRepositoryRoot {
			// Strip base.target: root-relative components live directly under baseLink.
			base = path.Join(landscape.GetBaseLink(), directory.Path)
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

// WithComponentOptions scopes generation options to paths resolved by the registry.
func WithComponentOptions(opts RepositoryOptions, paths ComponentPaths) Options {
	return &componentOptions{RepositoryOptions: opts, paths: paths}
}

type componentLandscapeOptions struct {
	*componentOptions
	LandscapeSettings
}

func (o *componentLandscapeOptions) GetRelativeBaseComponentPath() string {
	return o.paths.BaseReference
}

// WithComponentLandscapeOptions scopes landscape options to paths resolved by the registry.
func WithComponentLandscapeOptions(opts RepositoryLandscapeOptions, paths ComponentPaths) LandscapeOptions {
	return &componentLandscapeOptions{
		componentOptions:  &componentOptions{RepositoryOptions: opts, paths: paths},
		LandscapeSettings: opts,
	}
}
