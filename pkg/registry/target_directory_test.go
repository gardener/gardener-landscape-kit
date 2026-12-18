// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package registry_test

import (
	"os"
	"path"
	"path/filepath"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/afero"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"

	"github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	"github.com/gardener/gardener-landscape-kit/pkg/cmd"
	generateoptions "github.com/gardener/gardener-landscape-kit/pkg/cmd/generate/options"
	"github.com/gardener/gardener-landscape-kit/pkg/components"
	. "github.com/gardener/gardener-landscape-kit/pkg/registry"
	componenttest "github.com/gardener/gardener-landscape-kit/pkg/utils/test"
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
		opts := &generateoptions.Options{Options: &cmd.Options{Log: logr.Discard()}, Config: config, TargetDirPath: "/repo"}
		base, err := components.NewRepositoryOptions(opts, fs)
		Expect(err).NotTo(HaveOccurred())
		landscape, err := components.NewRepositoryLandscapeOptions(opts, fs)
		Expect(err).NotTo(HaveOccurred())
		return config, base, landscape
	}

	It("preserves each workload's Flux Kustomization name, namespace, and kind when relocating output", func() {
		for _, factory := range ComponentList {
			component, err := factory()
			Expect(err).NotTo(HaveOccurred())
			metadata := component.GetComponentMetadata()
			if metadata.Name == "flux" || metadata.Name == "github" {
				continue
			}
			By("relocating " + metadata.Name)
			defaultConfig, defaultBase, defaultLandscape := newOptions(v1alpha1.ComponentConfiguration{Name: metadata.Name})
			defaultVector, err := defaultBase.GetComponentsVector("")
			Expect(err).NotTo(HaveOccurred())
			defaultRegistry := newReg(nil, defaultVector, nil)
			Expect(RegisterAllComponents(logr.Discard(), defaultRegistry, defaultConfig)).To(Succeed())
			Expect(defaultRegistry.GenerateLandscape(defaultLandscape)).To(Succeed())
			defaultPaths, err := components.ResolveComponentPaths(defaultLandscape, metadata)
			Expect(err).NotTo(HaveOccurred())
			original := readObject(defaultLandscape.GetFilesystem(), path.Join(defaultPaths.OutputRoot, defaultPaths.Directory, "flux-kustomization.yaml"))
			directory := path.Join("relocated", metadata.Name)
			config, base, landscape := newOptions(v1alpha1.ComponentConfiguration{Name: metadata.Name, TargetDirectory: directory})
			vector, err := base.GetComponentsVector("")
			Expect(err).NotTo(HaveOccurred())
			reg := newReg(nil, vector, nil)
			Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
			Expect(reg.GenerateBase(base)).To(Succeed())
			Expect(reg.GenerateLandscape(landscape)).To(Succeed())
			output := path.Join(components.DirName, directory)
			fs := landscape.GetFilesystem()
			relocated := readObject(fs, path.Join(landscape.GetTargetPath(), output, "flux-kustomization.yaml"))
			Expect(relocated.GetName()).To(Equal(original.GetName()))
			Expect(relocated.GetNamespace()).To(Equal(original.GetNamespace()))
			Expect(relocated.GetAPIVersion()).To(Equal(original.GetAPIVersion()))
			Expect(relocated.GetKind()).To(Equal(original.GetKind()))
			fluxPath, _, err := unstructured.NestedString(relocated.Object, "spec", "path")
			Expect(err).NotTo(HaveOccurred())
			Expect(fluxPath).To(Equal("landscapes/local/" + output))
			content, err := fs.ReadFile(path.Join(landscape.GetTargetPath(), output, "kustomization.yaml"))
			Expect(err).NotTo(HaveOccurred())
			relativeBase, err := filepath.Rel(path.Join("/", "landscapes/local", output), path.Join("/", "base/content", output))
			Expect(err).NotTo(HaveOccurred())
			var kustomize struct {
				Resources []string `json:"resources"`
			}
			Expect(yaml.Unmarshal(content, &kustomize)).To(Succeed())
			Expect(kustomize.Resources).To(ContainElement(relativeBase))
			Expect(fs.DirExists(path.Join(landscape.GetTargetPath(), defaultPaths.Directory))).To(BeFalse())
			Expect(fs.Exists(path.Join(base.GetTargetPath(), output, "kustomization.yaml"))).To(BeTrue())
		}
	})

	DescribeTable("checks default and custom directory intersections", func(garden, operator string, valid bool) {
		config, base, _ := newOptions(
			v1alpha1.ComponentConfiguration{Name: "garden", TargetDirectory: garden},
			v1alpha1.ComponentConfiguration{Name: "gardener-operator", TargetDirectory: operator},
		)
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		err = RegisterAllComponents(logr.Discard(), newReg(nil, vector, nil), config)
		if valid {
			Expect(err).NotTo(HaveOccurred())
		} else {
			Expect(err).To(MatchError(ContainSubstring("conflicting target directories")))
		}
	},
		Entry("equal", "custom/garden", "custom/garden", false),
		Entry("equal ignoring case", "Custom/Garden", "custom/garden", false),
		Entry("ancestor", "custom", "custom/operator", false),
		Entry("ancestor ignoring case", "CUSTOM", "custom/operator", false),
		Entry("descendant ignoring case", "custom/garden", "CUSTOM", false),
		Entry("default", "gardener/operator", "", false),
		Entry("default ignoring case", "Gardener/Operator", "", false),
		Entry("shared prefix", "custom/garden", "custom/garden-other", true),
		Entry("shared prefix ignoring case", "Custom/Garden", "custom/garden-other", true),
	)

	It("rejects repository-root collisions before component generation", func() {
		_, base, _ := newOptions()
		root := &mockComponent{metadata: &components.Metadata{Name: "root", Directory: "$REPO_ROOT/content"}}
		workload := &mockComponent{metadata: &components.Metadata{Name: "workload", Directory: "$TARGET_DIR/custom/default"}}
		reg := newReg(nil, nil, nil)
		Expect(reg.RegisterComponent(logr.Discard(), root)).To(Succeed())
		Expect(reg.RegisterComponent(logr.Discard(), workload)).To(Succeed())
		Expect(reg.GenerateBase(base)).To(MatchError(ContainSubstring("conflicting target directories")))
		Expect(root.generateBaseCalled).To(BeFalse())
		Expect(workload.generateBaseCalled).To(BeFalse())
	})

	DescribeTable("rejects overrides for fixed locations", func(name string) {
		config, base, _ := newOptions(v1alpha1.ComponentConfiguration{Name: name, TargetDirectory: "custom/location"})
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		Expect(RegisterAllComponents(logr.Discard(), newReg(nil, vector, nil), config)).To(MatchError(ContainSubstring("target directory overrides are not supported")))
	}, Entry("Flux", "flux"), Entry("GitHub", "github"))

	It("reads component-local chart overrides from the relocated directory", func() {
		config, base, landscape := newOptions(v1alpha1.ComponentConfiguration{Name: "gardener-operator", TargetDirectory: "custom/operator"})
		fs := landscape.GetFilesystem()
		output := path.Join(landscape.GetTargetPath(), "components/custom/operator")
		Expect(fs.MkdirAll(output, 0700)).To(Succeed())
		Expect(fs.WriteFile(path.Join(output, "components.yaml"), []byte(`components:
- name: github.com/gardener/gardener
  resources:
    operator:
      helmChart:
        repository: registry.example.org/custom/operator
        tag: v1.100.0
`), 0600)).To(Succeed())
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		reg := newReg(nil, vector, nil)
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		object := readObject(fs, path.Join(output, "oci-repository.yaml"))
		url, _, err := unstructured.NestedString(object.Object, "spec", "url")
		Expect(err).NotTo(HaveOccurred())
		Expect(url).To(Equal("oci://registry.example.org/custom/operator"))
	})

	DescribeTable("keeps Flux discovery buildable", func(workloads bool) {
		entries := []v1alpha1.ComponentConfiguration{{Name: "flux"}}
		if workloads {
			entries = append(entries, v1alpha1.ComponentConfiguration{Name: "garden", TargetDirectory: "custom/garden"})
		}
		config, base, landscape := newOptions(entries...)
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		reg := newReg(nil, vector, nil)
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		build, err := componenttest.KustomizeDir(landscape.GetFilesystem(), path.Join(landscape.GetTargetPath(), "components"))
		Expect(err).NotTo(HaveOccurred())
		if workloads {
			Expect(string(build)).To(ContainSubstring("name: garden"))
		} else {
			Expect(build).To(BeEmpty())
		}
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
	}, Entry("relocated workload", true), Entry("no workloads", false))

	It("discovers manually placed components without configuration entries", func() {
		config, base, landscape := newOptions(v1alpha1.ComponentConfiguration{Name: "flux"})
		fs := landscape.GetFilesystem()
		directory := path.Join(landscape.GetTargetPath(), "components/external/team")
		Expect(fs.MkdirAll(directory, 0700)).To(Succeed())
		manifest := []byte("apiVersion: kustomize.toolkit.fluxcd.io/v1\nkind: Kustomization\nmetadata:\n  name: external-team\n")
		Expect(fs.WriteFile(path.Join(directory, "flux-kustomization.yaml"), manifest, 0600)).To(Succeed())
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		reg := newReg(nil, vector, nil)
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		build, err := componenttest.KustomizeDir(fs, path.Join(landscape.GetTargetPath(), "components"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(build)).To(ContainSubstring("name: external-team"))
		content, err := fs.ReadFile(path.Join(directory, "flux-kustomization.yaml"))
		Expect(err).NotTo(HaveOccurred())
		Expect(content).To(Equal(manifest))
	})

	It("resolves overrides with a repository-root landscape target", func() {
		config, base, _ := newOptions(
			v1alpha1.ComponentConfiguration{Name: "flux"},
			v1alpha1.ComponentConfiguration{Name: "garden", TargetDirectory: "custom/garden"},
		)
		config.Repositories.Landscape.Target = "."
		landscape, err := components.NewRepositoryLandscapeOptions(&generateoptions.Options{
			Options: &cmd.Options{Log: logr.Discard()}, Config: config, TargetDirPath: "/repo",
		}, base.GetFilesystem())
		Expect(err).NotTo(HaveOccurred())
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		reg := newReg(nil, vector, nil)
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		build, err := componenttest.KustomizeDir(landscape.GetFilesystem(), "/repo/components")
		Expect(err).NotTo(HaveOccurred())
		Expect(string(build)).To(ContainSubstring("path: components/custom/garden"))
	})

	It("rejects symlinked output before generating any components", func() {
		config, _, _ := newOptions(
			v1alpha1.ComponentConfiguration{Name: "flux"},
			v1alpha1.ComponentConfiguration{Name: "garden", TargetDirectory: "custom/garden"},
		)
		sandbox := GinkgoT().TempDir()
		repo := filepath.Join(sandbox, "repo")
		outside := filepath.Join(sandbox, "outside")
		Expect(os.MkdirAll(filepath.Join(repo, "landscapes/local/components"), 0700)).To(Succeed())
		Expect(os.MkdirAll(outside, 0700)).To(Succeed())
		Expect(os.Symlink(outside, filepath.Join(repo, "landscapes/local/components/custom"))).To(Succeed())
		landscape, err := components.NewRepositoryLandscapeOptions(&generateoptions.Options{
			Options: &cmd.Options{Log: logr.Discard()}, Config: config, TargetDirPath: repo,
		}, afero.Afero{Fs: afero.NewOsFs()})
		Expect(err).NotTo(HaveOccurred())
		vector, err := landscape.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		reg := newReg(nil, vector, nil)
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(MatchError(ContainSubstring("contains symlink")))
		Expect(landscape.GetFilesystem().Exists(filepath.Join(repo, "landscapes/local/flux"))).To(BeFalse())
		entries, err := os.ReadDir(outside)
		Expect(err).NotTo(HaveOccurred())
		Expect(entries).To(BeEmpty())
	})

	It("does not overwrite a workload at the discovery root", func() {
		config, base, landscape := newOptions(v1alpha1.ComponentConfiguration{Name: "flux"})
		fs := landscape.GetFilesystem()
		Expect(fs.MkdirAll(path.Join(landscape.GetTargetPath(), "components"), 0700)).To(Succeed())
		filename := path.Join(landscape.GetTargetPath(), "components/flux-kustomization.yaml")
		Expect(fs.WriteFile(filename, []byte("kind: Kustomization\n"), 0600)).To(Succeed())
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		reg := newReg(nil, vector, nil)
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(MatchError(ContainSubstring("components/ is reserved for Flux discovery")))
		Expect(fs.DirExists(path.Join(landscape.GetTargetPath(), "flux"))).To(BeFalse())
	})
})

func readObject(fs afero.Afero, filename string) unstructured.Unstructured {
	GinkgoHelper()
	content, err := fs.ReadFile(filename)
	Expect(err).NotTo(HaveOccurred())
	var object unstructured.Unstructured
	Expect(yaml.Unmarshal(content, &object.Object)).To(Succeed())
	return object
}
