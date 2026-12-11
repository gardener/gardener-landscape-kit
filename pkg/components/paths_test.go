// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package components_test

import (
	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/afero"

	"github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	"github.com/gardener/gardener-landscape-kit/pkg/cmd"
	generateoptions "github.com/gardener/gardener-landscape-kit/pkg/cmd/generate/options"
	"github.com/gardener/gardener-landscape-kit/pkg/components"
)

var _ = Describe("Component paths", func() {
	It("takes complete defaults from metadata and normalizes overrides", func() {
		metadata := &components.Metadata{Name: "example", Directory: "custom/default"}
		Expect(components.ResolveComponentDirectory(metadata, "")).To(Equal(components.ComponentDirectory{Path: "custom/default"}))
		Expect(components.ResolveComponentDirectory(metadata, "./relocated//example/")).To(Equal(components.ComponentDirectory{Path: "components/relocated/example"}))
		Expect(metadata.Directory).To(Equal("custom/default"))
	})

	DescribeTable("resolves filesystem and repository paths without component-name conventions", func(directory components.ComponentDirectory, expected components.ComponentPaths) {
		config := &v1alpha1.LandscapeKitConfiguration{Repositories: &v1alpha1.RepositoriesConfig{
			Base:      &v1alpha1.BaseRepositoryConfig{Target: "content"},
			Landscape: &v1alpha1.LandscapeRepositoryConfig{Target: "landscapes/local", BaseLink: "base"},
		}}
		v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(config)
		opts, err := components.NewLandscapeOptions(&generateoptions.Options{
			Options: &cmd.Options{Log: logr.Discard()}, TargetDirPath: "/repo", Config: config,
		}, afero.Afero{Fs: afero.NewMemMapFs()})
		Expect(err).NotTo(HaveOccurred())
		_, isComponentOptions := opts.(components.LandscapeOptions)
		Expect(isComponentOptions).To(BeFalse())
		paths, err := components.ResolveComponentPaths(opts, directory)
		Expect(err).NotTo(HaveOccurred())
		Expect(paths).To(Equal(expected))
	},
		Entry("workload default", components.ComponentDirectory{Path: "components/gardener/garden"}, components.ComponentPaths{
			OutputRoot: "/repo/landscapes/local", Directory: "components/gardener/garden",
			RepositoryPath: "landscapes/local/components/gardener/garden",
			BaseReference:  "../../../../../base/content/components/gardener/garden",
		}),
		Entry("relocated workload", components.ComponentDirectory{Path: "components/custom/garden"}, components.ComponentPaths{
			OutputRoot: "/repo/landscapes/local", Directory: "components/custom/garden",
			RepositoryPath: "landscapes/local/components/custom/garden", BaseReference: "../../../../../base/content/components/custom/garden",
		}),
		Entry("Flux default", components.ComponentDirectory{Path: "flux"}, components.ComponentPaths{
			OutputRoot: "/repo/landscapes/local", Directory: "flux",
			RepositoryPath: "landscapes/local/flux", BaseReference: "../../../base/content/flux",
		}),
		Entry("GitHub default", components.ComponentDirectory{Path: ".github", AtRepositoryRoot: true}, components.ComponentPaths{
			OutputRoot: "/repo", Directory: ".github", RepositoryPath: ".github", BaseReference: "../base/.github",
		}),
		Entry("arbitrary root-relative component", components.ComponentDirectory{Path: "tooling", AtRepositoryRoot: true}, components.ComponentPaths{
			OutputRoot: "/repo", Directory: "tooling", RepositoryPath: "tooling", BaseReference: "../base/tooling",
		}),
	)

	It("supports repository-root targets and relative filesystem roots", func() {
		config := &v1alpha1.LandscapeKitConfiguration{Repositories: &v1alpha1.RepositoriesConfig{
			Base:      &v1alpha1.BaseRepositoryConfig{Target: "."},
			Landscape: &v1alpha1.LandscapeRepositoryConfig{Target: ".", BaseLink: "base"},
		}}
		v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(config)
		opts, err := components.NewLandscapeOptions(&generateoptions.Options{
			Options: &cmd.Options{Log: logr.Discard()}, TargetDirPath: "repo", Config: config,
		}, afero.Afero{Fs: afero.NewMemMapFs()})
		Expect(err).NotTo(HaveOccurred())
		paths, err := components.ResolveComponentPaths(opts, components.ComponentDirectory{Path: "custom/garden"})
		Expect(err).NotTo(HaveOccurred())
		Expect(paths.RepositoryPath).To(Equal("custom/garden"))
		Expect(paths.OutputRoot).To(Equal("repo"))
		Expect(paths.BaseReference).To(Equal("../../base/custom/garden"))
	})

	newBaseOptions := func() (afero.Afero, components.RepositoryOptions) {
		fs := afero.Afero{Fs: afero.NewMemMapFs()}
		config := &v1alpha1.LandscapeKitConfiguration{Repositories: &v1alpha1.RepositoriesConfig{Base: &v1alpha1.BaseRepositoryConfig{Target: "content"}}}
		v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(config)
		opts, err := components.NewOptions(&generateoptions.Options{
			Options: &cmd.Options{Log: logr.Discard()}, TargetDirPath: "/repo", Config: config,
		}, fs)
		Expect(err).NotTo(HaveOccurred())
		return fs, opts
	}

	It("keeps repository settings separate from a component's output origin", func() {
		_, opts := newBaseOptions()
		paths, err := components.ResolveComponentPaths(opts, components.ComponentDirectory{Path: "tooling", AtRepositoryRoot: true})
		Expect(err).NotTo(HaveOccurred())
		scoped := components.WithComponentOptions(opts, paths)
		Expect(scoped.GetComponentTargetDirectory()).To(Equal("tooling"))
		Expect(scoped.GetComponentRepositoryPath()).To(Equal("tooling"))
		Expect(scoped.GetTargetPath()).To(Equal("/repo"))
		Expect(opts.GetTargetPath()).To(Equal("/repo/content"))
		_, isComponentOptions := opts.(components.Options)
		Expect(isComponentOptions).To(BeFalse())
	})

	It("reads local component vectors relative to the resolved output origin", func() {
		fs, opts := newBaseOptions()
		Expect(fs.MkdirAll("/repo/tooling", 0700)).To(Succeed())
		Expect(fs.WriteFile("/repo/tooling/components.yaml", []byte(`components:
- name: github.com/gardener/gardener
  resources:
    operator:
      helmChart:
        ref: local.registry/operator:v1.100.0
`), 0600)).To(Succeed())
		paths, err := components.ResolveComponentPaths(opts, components.ComponentDirectory{Path: "tooling", AtRepositoryRoot: true})
		Expect(err).NotTo(HaveOccurred())
		scoped := components.WithComponentOptions(opts, paths)
		vector, err := scoped.GetComponentsVector(scoped.GetComponentTargetDirectory())
		Expect(err).NotTo(HaveOccurred())
		component := vector.FindComponentVector("github.com/gardener/gardener")
		Expect(component).NotTo(BeNil())
		Expect(component.Resources["operator"].HelmChart.Ref).NotTo(BeNil())
		Expect(*component.Resources["operator"].HelmChart.Ref).To(Equal("local.registry/operator:v1.100.0"))
	})
})
