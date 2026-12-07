// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package registry_test

import (
	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/afero"

	"github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	"github.com/gardener/gardener-landscape-kit/pkg/cmd"
	generateoptions "github.com/gardener/gardener-landscape-kit/pkg/cmd/generate/options"
	"github.com/gardener/gardener-landscape-kit/pkg/components"
	. "github.com/gardener/gardener-landscape-kit/pkg/registry"
)

var _ = Describe("Component target directories", func() {
	newOptions := func(entries ...v1alpha1.ComponentConfiguration) (*v1alpha1.LandscapeKitConfiguration, components.RepositoryOptions, components.RepositoryLandscapeOptions) {
		config := &v1alpha1.LandscapeKitConfiguration{
			Components: entries,
			Repositories: &v1alpha1.RepositoriesConfig{
				Base:      &v1alpha1.BaseRepositoryConfig{Target: "content"},
				Landscape: &v1alpha1.LandscapeRepositoryConfig{URL: "https://example.org/landscape", BaseLink: "base", Target: "landscapes/local"},
			},
		}
		v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(config)
		fs := afero.Afero{Fs: afero.NewMemMapFs()}
		Expect(fs.MkdirAll("/repo/content", 0700)).To(Succeed())
		Expect(fs.MkdirAll("/repo/landscapes/local", 0700)).To(Succeed())
		generateOpts := &generateoptions.Options{Options: &cmd.Options{Log: logr.Discard()}, Config: config, TargetDirPath: "/repo"}
		base, err := components.NewOptions(generateOpts, fs)
		Expect(err).NotTo(HaveOccurred())
		landscape, err := components.NewLandscapeOptions(generateOpts, fs)
		Expect(err).NotTo(HaveOccurred())
		return config, base, landscape
	}

	It("supplies resolved paths for arbitrary metadata defaults and repository-root origins", func() {
		_, base, landscape := newOptions()
		metadata := &components.Metadata{Name: "example", Directory: "custom/default"}
		var receivedBase components.Options
		var receivedLandscape components.LandscapeOptions
		var receivedRootBase components.Options
		var receivedRootLandscape components.LandscapeOptions
		example := &mockComponent{
			metadata:              metadata,
			generateBaseFunc:      func(opts components.Options) error { receivedBase = opts; return nil },
			generateLandscapeFunc: func(opts components.LandscapeOptions) error { receivedLandscape = opts; return nil },
		}
		root := &mockComponent{
			metadata:              &components.Metadata{Name: "root", Directory: "tooling", DirectoryAtRepositoryRoot: true},
			generateBaseFunc:      func(opts components.Options) error { receivedRootBase = opts; return nil },
			generateLandscapeFunc: func(opts components.LandscapeOptions) error { receivedRootLandscape = opts; return nil },
		}
		reg := New(nil, nil)
		Expect(reg.RegisterComponent(logr.Discard(), example, components.ResolveComponentDirectory(example.GetComponentMetadata(), ""))).To(Succeed())
		Expect(reg.RegisterComponent(logr.Discard(), root, components.ResolveComponentDirectory(root.GetComponentMetadata(), ""))).To(Succeed())
		// Registration retains the effective directory rather than consulting mutable metadata again.
		metadata.Directory = "changed"
		Expect(reg.GenerateBase(base)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		Expect(receivedBase.GetComponentTargetDirectory()).To(Equal("custom/default"))
		Expect(receivedBase.GetComponentRepositoryPath()).To(Equal("content/custom/default"))
		Expect(receivedRootBase.GetTargetPath()).To(Equal("/repo"))
		Expect(receivedRootBase.GetComponentRepositoryPath()).To(Equal("tooling"))
		Expect(receivedLandscape.GetComponentRepositoryPath()).To(Equal("landscapes/local/custom/default"))
		Expect(receivedLandscape.GetRelativeBaseComponentPath()).To(Equal("../../../../base/content/custom/default"))
		Expect(receivedRootLandscape.GetRelativeBaseComponentPath()).To(Equal("../base/tooling"))
	})
})
