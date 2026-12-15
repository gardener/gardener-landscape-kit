// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package test

import (
	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"

	"github.com/gardener/gardener-landscape-kit/pkg/components"
)

// ComponentOptions supplies the same resolved default paths that the registry passes to a component.
func ComponentOptions(component components.MetadataInterface, opts components.RepositoryOptions) components.Options {
	ginkgo.GinkgoHelper()
	paths, err := components.ResolveComponentPaths(opts, component.GetComponentMetadata())
	gomega.Expect(err).NotTo(gomega.HaveOccurred())
	return components.NewOptions(opts, paths)
}

// ComponentLandscapeOptions supplies scoped landscape options for a component's default paths.
func ComponentLandscapeOptions(component components.MetadataInterface, opts components.RepositoryLandscapeOptions) components.LandscapeOptions {
	ginkgo.GinkgoHelper()
	paths, err := components.ResolveComponentPaths(opts, component.GetComponentMetadata())
	gomega.Expect(err).NotTo(gomega.HaveOccurred())
	return components.NewLandscapeOptions(opts, paths)
}
