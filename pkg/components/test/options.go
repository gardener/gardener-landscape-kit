// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

// Package test provides scoped options for testing components outside the registry.
package test

import "github.com/gardener/gardener-landscape-kit/pkg/components"

// Options supplies the same resolved default paths that the registry passes to a component.
func Options(component components.MetadataInterface, opts components.RepositoryOptions) components.Options {
	directory := components.ResolveComponentDirectory(component.GetComponentMetadata(), "")
	paths, err := components.ResolveComponentPaths(opts, directory)
	if err != nil {
		panic(err)
	}
	return components.WithComponentOptions(opts, paths)
}

// LandscapeOptions supplies scoped landscape options for a component's default paths.
func LandscapeOptions(component components.MetadataInterface, opts components.RepositoryLandscapeOptions) components.LandscapeOptions {
	directory := components.ResolveComponentDirectory(component.GetComponentMetadata(), "")
	paths, err := components.ResolveComponentPaths(opts, directory)
	if err != nil {
		panic(err)
	}
	return components.WithComponentLandscapeOptions(opts, paths)
}
