// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package registry_test

import (
	"path"
	"path/filepath"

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
	newOptions := func(entries ...v1alpha1.ComponentConfiguration) (*v1alpha1.LandscapeKitConfiguration, components.Options, components.LandscapeOptions) {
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

	It("relocates every registered component without changing its resource identity", func() {
		for _, factory := range ComponentList {
			component, err := factory()
			Expect(err).NotTo(HaveOccurred())
			metadata := component.GetComponentMetadata()
			By("relocating " + metadata.Name)
			directory := path.Join("relocated", metadata.Name)
			config, base, landscape := newOptions(v1alpha1.ComponentConfiguration{Name: metadata.Name, TargetDirectory: "./" + directory + "/"})
			vector, err := base.GetComponentsVector("")
			Expect(err).NotTo(HaveOccurred())
			reg := New(nil, vector)
			Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
			Expect(reg.GenerateBase(base)).To(Succeed())
			Expect(reg.GenerateLandscape(landscape)).To(Succeed())
			fs := base.GetFilesystem()
			Expect(fs.DirExists(path.Join(landscape.GetTargetPath(), directory))).To(BeTrue())
			switch metadata.Name {
			case "flux":
				content, err := fs.ReadFile(path.Join(landscape.GetTargetPath(), directory, "flux-system/gotk-sync.yaml"))
				Expect(err).NotTo(HaveOccurred())
				Expect(string(content)).To(ContainSubstring("path: ./landscapes/local/" + directory))
				Expect(fs.Exists(path.Join(landscape.GetTargetPath(), directory, "flux-system/.gitignore"))).To(BeTrue())
				Expect(fs.Exists(path.Join(landscape.GetTargetPath(), ".glk/defaults", directory, "flux-system/.gitignore"))).To(BeTrue())
				Expect(fs.DirExists(path.Join(landscape.GetTargetPath(), metadata.Directory))).To(BeFalse())
			case "github":
				Expect(fs.Exists(path.Join(base.GetTargetPath(), directory, "workflows/glk.yaml"))).To(BeTrue())
				Expect(fs.Exists(path.Join(landscape.GetTargetPath(), directory, "workflows/glk.yaml"))).To(BeTrue())
				Expect(fs.DirExists("/repo/.github")).To(BeFalse())
			default:
				Expect(fs.Exists(path.Join(base.GetTargetPath(), directory, "kustomization.yaml"))).To(BeTrue())
				content, err := fs.ReadFile(path.Join(landscape.GetTargetPath(), directory, "flux-kustomization.yaml"))
				Expect(err).NotTo(HaveOccurred())
				Expect(string(content)).To(ContainSubstring("path: landscapes/local/" + directory))
				content, err = fs.ReadFile(path.Join(landscape.GetTargetPath(), directory, "kustomization.yaml"))
				Expect(err).NotTo(HaveOccurred())
				relativeBase, err := filepath.Rel(path.Join("/", "landscapes/local", directory), path.Join("/", "base/content", directory))
				Expect(err).NotTo(HaveOccurred())
				Expect(string(content)).To(ContainSubstring("- " + relativeBase))
				Expect(fs.DirExists(path.Join(base.GetTargetPath(), components.DirName, metadata.Directory))).To(BeFalse())
				Expect(fs.DirExists(path.Join(landscape.GetTargetPath(), components.DirName, metadata.Directory))).To(BeFalse())
			}
		}
	})

	DescribeTable("rejects conflicting output directories before generation", func(entries []v1alpha1.ComponentConfiguration) {
		config, base, _ := newOptions(entries...)
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		Expect(RegisterAllComponents(logr.Discard(), New(nil, vector), config)).To(MatchError(ContainSubstring("conflicting target directories")))
	},
		Entry("same directory", []v1alpha1.ComponentConfiguration{{Name: "garden", TargetDirectory: "custom/garden"}, {Name: "gardener-operator", TargetDirectory: "./custom//garden/"}}),
		Entry("ancestor directory", []v1alpha1.ComponentConfiguration{{Name: "garden", TargetDirectory: "custom"}, {Name: "gardener-operator", TargetDirectory: "custom/operator"}}),
		Entry("default directory", []v1alpha1.ComponentConfiguration{{Name: "garden", TargetDirectory: "components/gardener/operator"}, {Name: "gardener-operator"}}),
		Entry("Flux directory", []v1alpha1.ComponentConfiguration{{Name: "garden", TargetDirectory: "flux/custom"}, {Name: "flux"}}),
		Entry("target root", []v1alpha1.ComponentConfiguration{{Name: "garden", TargetDirectory: "."}, {Name: "gardener-operator"}}),
	)

	It("preserves local component vector overrides in the relocated directory", func() {
		config, base, landscape := newOptions(v1alpha1.ComponentConfiguration{Name: "gardener-operator", TargetDirectory: "custom/operator"})
		fs := base.GetFilesystem()
		Expect(fs.WriteFile("/repo/content/custom/operator/components.yaml", []byte(`components:
- name: github.com/gardener/gardener
  resources:
    operator:
      helmChart:
        repository: registry.example.org/custom/operator
        tag: v1.100.0
`), 0600)).To(Succeed())
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		reg := New(nil, vector)
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateBase(base)).To(Succeed())
		Expect(fs.WriteFile("/repo/landscapes/local/custom/operator/components.yaml", []byte(`components:
- name: github.com/gardener/gardener
  resources:
    operator:
      helmChart:
        repository: registry.example.org/custom/operator
        tag: v1.100.0
`), 0600)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		content, err := fs.ReadFile("/repo/landscapes/local/custom/operator/oci-repository.yaml")
		Expect(err).NotTo(HaveOccurred())
		Expect(string(content)).To(ContainSubstring("v1.100.0"))
		Expect(string(content)).To(ContainSubstring("registry.example.org/custom/operator"))
	})

	DescribeTable("keeps non-component output outside Flux discovery", func(name string) {
		entries := []v1alpha1.ComponentConfiguration{{Name: name, TargetDirectory: "components/bootstrap"}}
		if name != "flux" {
			entries = append(entries, v1alpha1.ComponentConfiguration{Name: "flux"})
		}
		config, base, _ := newOptions(entries...)
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		Expect(RegisterAllComponents(logr.Discard(), New(nil, vector), config)).To(MatchError(ContainSubstring("conflicts with Flux's component discovery directory")))
	}, Entry("Flux bootstrap", "flux"), Entry("GitHub workflows", "github"))

	It("keeps relocated components discoverable by Flux and regenerates idempotently", func() {
		config, base, landscape := newOptions(
			v1alpha1.ComponentConfiguration{Name: "flux", TargetDirectory: "gitops/flux"},
			v1alpha1.ComponentConfiguration{Name: "garden", TargetDirectory: "custom/garden"},
			v1alpha1.ComponentConfiguration{Name: "gardener-operator", TargetDirectory: "components/custom/operator"},
		)
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		reg := New(nil, vector)
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		fs := landscape.GetFilesystem()
		filename := "/repo/landscapes/local/gitops/flux/glk-components.yaml"
		initial, err := fs.ReadFile(filename)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(initial)).To(ContainSubstring("name: glk-components-garden"))
		Expect(string(initial)).To(ContainSubstring("path: landscapes/local/custom/garden"))
		Expect(string(initial)).To(ContainSubstring("path: landscapes/local/components"))
		Expect(string(initial)).NotTo(ContainSubstring("glk-components-gardener-operator"))
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		content, err := fs.ReadFile(filename)
		Expect(err).NotTo(HaveOccurred())
		Expect(content).To(Equal(initial))
	})
})
