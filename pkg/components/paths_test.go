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
	DescribeTable("resolves filesystem and repository paths from component metadata", func(metadata *components.Metadata, expected components.ComponentPaths) {
		config := &v1alpha1.LandscapeKitConfiguration{Repositories: &v1alpha1.RepositoriesConfig{
			Base:      &v1alpha1.BaseRepositoryConfig{Target: "content"},
			Landscape: &v1alpha1.LandscapeRepositoryConfig{Target: "landscapes/local", BaseLink: "base"},
		}}
		v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(config)
		opts, err := components.NewRepositoryLandscapeOptions(&generateoptions.Options{
			Options: &cmd.Options{Log: logr.Discard()}, TargetDirPath: "/repo", Config: config,
		}, afero.Afero{Fs: afero.NewMemMapFs()})
		Expect(err).NotTo(HaveOccurred())
		_, isComponentOptions := opts.(components.LandscapeOptions)
		Expect(isComponentOptions).To(BeFalse())

		paths, err := components.ResolveComponentPaths(opts, metadata)
		Expect(err).NotTo(HaveOccurred())
		Expect(paths).To(Equal(expected))

		scoped := components.NewLandscapeOptions(opts, paths)
		Expect(scoped.GetRelativeBaseComponentPath()).To(Equal(expected.BaseReference))
	},
		Entry("workload default", &components.Metadata{Directory: "$COMPONENTS_ROOT/gardener/garden"}, components.ComponentPaths{
			OutputRoot:     "/repo/landscapes/local",
			Directory:      "components/gardener/garden",
			RepositoryPath: "landscapes/local/components/gardener/garden",
			BaseReference:  "../../../../../base/content/components/gardener/garden",
		}),
		Entry("components-root override", &components.Metadata{Directory: "$COMPONENTS_ROOT/custom/garden"}, components.ComponentPaths{
			OutputRoot:     "/repo/landscapes/local",
			Directory:      "components/custom/garden",
			RepositoryPath: "landscapes/local/components/custom/garden",
			BaseReference:  "../../../../../base/content/components/custom/garden",
		}),
		Entry("Flux default", &components.Metadata{Directory: "$TARGET_DIR/flux"}, components.ComponentPaths{
			OutputRoot:     "/repo/landscapes/local",
			Directory:      "flux",
			RepositoryPath: "landscapes/local/flux",
			BaseReference:  "../../../base/content/flux",
		}),
		Entry("GitHub default", &components.Metadata{Directory: "$REPO_ROOT/.github"}, components.ComponentPaths{
			OutputRoot:     "/repo",
			Directory:      ".github",
			RepositoryPath: ".github",
			BaseReference:  "../base/.github",
		}),
		Entry("arbitrary root-relative component", &components.Metadata{Directory: "$REPO_ROOT/tooling"}, components.ComponentPaths{
			OutputRoot:     "/repo",
			Directory:      "tooling",
			RepositoryPath: "tooling",
			BaseReference:  "../base/tooling",
		}),
	)

	It("supports repository-root targets and relative filesystem roots", func() {
		config := &v1alpha1.LandscapeKitConfiguration{Repositories: &v1alpha1.RepositoriesConfig{
			Base:      &v1alpha1.BaseRepositoryConfig{Target: "."},
			Landscape: &v1alpha1.LandscapeRepositoryConfig{Target: ".", BaseLink: "base"},
		}}
		v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(config)
		opts, err := components.NewRepositoryLandscapeOptions(&generateoptions.Options{
			Options: &cmd.Options{Log: logr.Discard()}, TargetDirPath: "repo", Config: config,
		}, afero.Afero{Fs: afero.NewMemMapFs()})
		Expect(err).NotTo(HaveOccurred())
		paths, err := components.ResolveComponentPaths(opts, &components.Metadata{Directory: "$TARGET_DIR/custom/garden"})
		Expect(err).NotTo(HaveOccurred())
		Expect(paths.RepositoryPath).To(Equal("custom/garden"))
		Expect(paths.OutputRoot).To(Equal("repo"))
		Expect(paths.BaseReference).To(Equal("../../base/custom/garden"))
	})

	DescribeTable("rejects unsafe or unsupported directory values", func(directory string) {
		_, err := components.ResolveComponentPaths(nil, &components.Metadata{Directory: directory})
		Expect(err).To(HaveOccurred())
	},
		Entry("unprefixed path", "components/gardener/garden"),
		Entry("unknown prefix", "$HOME/etc"),
		Entry("bare prefix", "$REPO_ROOT"),
		Entry("empty path", "$TARGET_DIR/"),
		Entry("parent traversal", "$REPO_ROOT/../etc/passwd"),
		Entry("nested traversal", "$COMPONENTS_ROOT/a/../../b"),
		Entry("dot segment", "$TARGET_DIR/./foo"),
		Entry("empty segment", "$TARGET_DIR/a//b"),
		Entry("shell syntax", "$REPO_ROOT/$(id)"),
		Entry("shell separator", "$REPO_ROOT/foo;bar"),
		Entry("backslash", "$REPO_ROOT/foo\\bar"),
		Entry("space", "$REPO_ROOT/foo bar"),
		Entry("nested placeholder", "$REPO_ROOT/foo/$OTHER"),
	)

	newBaseOptions := func() (afero.Afero, components.RepositoryOptions) {
		fs := afero.Afero{Fs: afero.NewMemMapFs()}
		config := &v1alpha1.LandscapeKitConfiguration{Repositories: &v1alpha1.RepositoriesConfig{Base: &v1alpha1.BaseRepositoryConfig{Target: "content"}}}
		v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(config)
		opts, err := components.NewRepositoryOptions(&generateoptions.Options{
			Options: &cmd.Options{Log: logr.Discard()}, TargetDirPath: "/repo", Config: config,
		}, fs)
		Expect(err).NotTo(HaveOccurred())
		return fs, opts
	}

	It("keeps repository settings separate from a component's output origin", func() {
		_, opts := newBaseOptions()
		paths, err := components.ResolveComponentPaths(opts, &components.Metadata{Directory: "$REPO_ROOT/tooling"})
		Expect(err).NotTo(HaveOccurred())
		scoped := components.NewOptions(opts, paths)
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
		paths, err := components.ResolveComponentPaths(opts, &components.Metadata{Directory: "$REPO_ROOT/tooling"})
		Expect(err).NotTo(HaveOccurred())
		scoped := components.NewOptions(opts, paths)
		vector, err := scoped.GetComponentsVector(scoped.GetComponentTargetDirectory())
		Expect(err).NotTo(HaveOccurred())
		component := vector.FindComponentVector("github.com/gardener/gardener")
		Expect(component).NotTo(BeNil())
		Expect(component.Resources["operator"].HelmChart.Ref).NotTo(BeNil())
		Expect(*component.Resources["operator"].HelmChart.Ref).To(Equal("local.registry/operator:v1.100.0"))
	})
})
