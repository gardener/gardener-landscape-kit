// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package registry_test

import (
	"bytes"
	"io"
	"os"
	"path"
	"path/filepath"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/afero"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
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

	It("validates arbitrary repository-root defaults against the actual generation target before writing", func() {
		_, base, _ := newOptions()
		root := &mockComponent{metadata: &components.Metadata{Name: "root", Directory: "content", DirectoryAtRepositoryRoot: true}}
		workload := &mockComponent{metadata: &components.Metadata{Name: "workload", Directory: "custom/default"}}
		reg := New(nil, nil)
		Expect(reg.RegisterComponent(logr.Discard(), root, components.ResolveComponentDirectory(root.GetComponentMetadata(), ""))).To(Succeed())
		Expect(reg.RegisterComponent(logr.Discard(), workload, components.ResolveComponentDirectory(workload.GetComponentMetadata(), ""))).To(Succeed())
		Expect(reg.GenerateBase(base)).To(MatchError(ContainSubstring("conflicting target directories")))
		Expect(root.generateBaseCalled).To(BeFalse())
		Expect(workload.generateBaseCalled).To(BeFalse())
	})

	It("allows directory names that share a prefix without overlapping", func() {
		config, base, _ := newOptions(
			v1alpha1.ComponentConfiguration{Name: "garden", TargetDirectory: "custom/garden"},
			v1alpha1.ComponentConfiguration{Name: "gardener-operator", TargetDirectory: "custom/garden-other"},
		)
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		Expect(RegisterAllComponents(logr.Discard(), New(nil, vector), config)).To(Succeed())
		Expect(base.GetFilesystem().DirExists("/repo/content/custom")).To(BeFalse())
	})

	It("preserves each workload's Flux resource identity when relocating its output", func() {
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
			defaultRegistry := New(nil, defaultVector)
			Expect(RegisterAllComponents(logr.Discard(), defaultRegistry, defaultConfig)).To(Succeed())
			Expect(defaultRegistry.GenerateLandscape(defaultLandscape)).To(Succeed())
			original := readObject(defaultLandscape.GetFilesystem(), path.Join(defaultLandscape.GetTargetPath(), metadata.Directory, "flux-kustomization.yaml"))
			directory := path.Join("relocated", metadata.Name)
			config, base, landscape := newOptions(v1alpha1.ComponentConfiguration{Name: metadata.Name, TargetDirectory: "./" + directory + "/"})
			vector, err := base.GetComponentsVector("")
			Expect(err).NotTo(HaveOccurred())
			reg := New(nil, vector)
			Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
			Expect(reg.GenerateBase(base)).To(Succeed())
			Expect(reg.GenerateLandscape(landscape)).To(Succeed())
			fs := base.GetFilesystem()
			outputDirectory := path.Join(components.DirName, directory)
			Expect(fs.DirExists(path.Join(landscape.GetTargetPath(), outputDirectory))).To(BeTrue())
			Expect(fs.Exists(path.Join(base.GetTargetPath(), outputDirectory, "kustomization.yaml"))).To(BeTrue())
			relocated := readObject(fs, path.Join(landscape.GetTargetPath(), outputDirectory, "flux-kustomization.yaml"))
			Expect(relocated.GetName()).To(Equal(original.GetName()))
			Expect(relocated.GetNamespace()).To(Equal(original.GetNamespace()))
			Expect(relocated.GetAPIVersion()).To(Equal(original.GetAPIVersion()))
			Expect(relocated.GetKind()).To(Equal(original.GetKind()))
			fluxPath, _, err := unstructured.NestedString(relocated.Object, "spec", "path")
			Expect(err).NotTo(HaveOccurred())
			Expect(fluxPath).To(Equal("landscapes/local/" + outputDirectory))
			content, err := fs.ReadFile(path.Join(landscape.GetTargetPath(), outputDirectory, "kustomization.yaml"))
			Expect(err).NotTo(HaveOccurred())
			relativeBase, err := filepath.Rel(path.Join("/", "landscapes/local", outputDirectory), path.Join("/", "base/content", outputDirectory))
			Expect(err).NotTo(HaveOccurred())
			var kustomize struct {
				Resources []string `json:"resources"`
			}
			Expect(yaml.Unmarshal(content, &kustomize)).To(Succeed())
			Expect(kustomize.Resources).To(ContainElement(relativeBase))
			Expect(fs.DirExists(path.Join(base.GetTargetPath(), metadata.Directory))).To(BeFalse())
			Expect(fs.DirExists(path.Join(landscape.GetTargetPath(), metadata.Directory))).To(BeFalse())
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
		Entry("default directory", []v1alpha1.ComponentConfiguration{{Name: "garden", TargetDirectory: "gardener/operator"}, {Name: "gardener-operator"}}),
	)

	DescribeTable("honors operator-local chart and image overrides", func(override, directory string) {
		config, base, landscape := newOptions(v1alpha1.ComponentConfiguration{Name: "gardener-operator", TargetDirectory: override})
		fs := landscape.GetFilesystem()
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		reg := New(nil, vector)
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		output := path.Join(landscape.GetTargetPath(), directory)
		before := readObject(fs, path.Join(output, "oci-repository.yaml"))
		Expect(fs.WriteFile(path.Join(output, "components.yaml"), []byte(`components:
- name: github.com/gardener/gardener
  resources:
    operator:
      helmChart:
        repository: registry.example.org/custom/operator
        tag: v1.100.0
  imageVectorOverwrite:
    images:
    - name: gardener-apiserver
      ref: registry.example.org/custom/gardener-apiserver:v1.100.0
`), 0600)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		after := readObject(fs, path.Join(output, "oci-repository.yaml"))
		url, _, err := unstructured.NestedString(after.Object, "spec", "url")
		Expect(err).NotTo(HaveOccurred())
		Expect(url).To(Equal("oci://registry.example.org/custom/operator"))
		Expect(after.Object["spec"]).NotTo(Equal(before.Object["spec"]))
		tag, _, err := unstructured.NestedString(after.Object, "spec", "ref", "tag")
		Expect(err).NotTo(HaveOccurred())
		Expect(tag).To(Equal("v1.100.0"))
		helm := readObject(fs, path.Join(output, "helm-release.yaml"))
		images, _, err := unstructured.NestedString(helm.Object, "spec", "values", "imageVectorOverwrite")
		Expect(err).NotTo(HaveOccurred())
		var imageVector struct {
			Images []map[string]string `json:"images"`
		}
		Expect(yaml.Unmarshal([]byte(images), &imageVector)).To(Succeed())
		Expect(imageVector.Images).To(ContainElement(map[string]string{
			"name": "gardener-apiserver", "ref": "registry.example.org/custom/gardener-apiserver:v1.100.0",
		}))
	},
		Entry("default output directory", "", "components/gardener/operator"),
		Entry("overridden output directory", "custom/operator", "components/custom/operator"),
	)

	DescribeTable("rejects Flux and GitHub target directory overrides before generation", func(name, directory string, enableFlux bool) {
		entries := []v1alpha1.ComponentConfiguration{{Name: name, TargetDirectory: directory}}
		if enableFlux && name != "flux" {
			entries = append(entries, v1alpha1.ComponentConfiguration{Name: "flux"})
		}
		config, base, _ := newOptions(entries...)
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		Expect(RegisterAllComponents(logr.Discard(), New(nil, vector), config)).To(MatchError(ContainSubstring("target directory overrides are not supported for component " + name)))
	},
		Entry("relocated Flux", "flux", "gitops/flux", true),
		Entry("explicit Flux default", "flux", "flux", true),
		Entry("relocated GitHub with Flux", "github", "custom/github", true),
		Entry("relocated GitHub without Flux", "github", "custom/github", false),
		Entry("explicit GitHub default", "github", ".github", false),
	)

	DescribeTable("discovers component Flux manifests without deploying workloads directly", func(gardenOverride, operatorOverride string) {
		config, base, landscape := newOptions(
			v1alpha1.ComponentConfiguration{Name: "flux"},
			v1alpha1.ComponentConfiguration{Name: "garden", TargetDirectory: gardenOverride},
			v1alpha1.ComponentConfiguration{Name: "gardener-operator", TargetDirectory: operatorOverride},
		)
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		reg := New(nil, vector)
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		fs := landscape.GetFilesystem()
		discovery := readObject(fs, "/repo/landscapes/local/flux/glk-components.yaml")
		discoveryPath, _, err := unstructured.NestedString(discovery.Object, "spec", "path")
		Expect(err).NotTo(HaveOccurred())
		Expect(discoveryPath).To(Equal("landscapes/local/components"))
		build, err := componenttest.KustomizeDir(fs, path.Join("/repo", discoveryPath))
		Expect(err).NotTo(HaveOccurred())
		objects := decodeObjects(build)
		Expect(objects).To(HaveLen(2))
		for _, object := range objects {
			Expect(object.GetAPIVersion()).To(Equal("kustomize.toolkit.fluxcd.io/v1"))
			Expect(object.GetKind()).To(Equal("Kustomization"))
		}
		gardenDirectory, operatorDirectory := "components/gardener/garden", "components/gardener/operator"
		if gardenOverride != "" {
			gardenDirectory = path.Join(components.DirName, gardenOverride)
		}
		if operatorOverride != "" {
			operatorDirectory = path.Join(components.DirName, operatorOverride)
		}
		garden := readObject(fs, path.Join(landscape.GetTargetPath(), gardenDirectory, "flux-kustomization.yaml"))
		operator := readObject(fs, path.Join(landscape.GetTargetPath(), operatorDirectory, "flux-kustomization.yaml"))
		Expect(objects).To(ConsistOf(garden, operator))
		// Matching the full objects also checks dependsOn, health checks, and reconciliation settings.
		Expect(fs.Exists("/repo/landscapes/local/flux/kustomization.yaml")).To(BeFalse())
		Expect(fs.DirExists("/repo/landscapes/local/flux/discovery")).To(BeFalse())
		filename := "/repo/landscapes/local/components/kustomization.yaml"
		initial, err := fs.ReadFile(filename)
		Expect(err).NotTo(HaveOccurred())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		content, err := fs.ReadFile(filename)
		Expect(err).NotTo(HaveOccurred())
		Expect(content).To(Equal(initial))
		Expect(string(content)).NotTo(ContainSubstring("../"))
	},
		Entry("mixed default and overridden output", "custom/garden", ""),
		Entry("all workload output overridden", "custom/garden", "custom/operator"),
		Entry("YAML-significant directory names", `custom/garden #blue`, `custom/operator: "blue"`),
		Entry("glob characters", "garden [blue]", "operator [blue]"),
		Entry("Flux-like names remain inside components", "flux/custom", "custom/operator"),
	)

	It("builds workload base references for YAML-significant directory names", func() {
		const directory = `custom/operator #blue: "primary"`
		config, base, landscape := newOptions(v1alpha1.ComponentConfiguration{Name: "gardener-operator", TargetDirectory: directory})
		fs := base.GetFilesystem()
		mountedBase, err := components.NewOptions(&generateoptions.Options{
			Options: &cmd.Options{Log: logr.Discard()}, Config: config, TargetDirPath: "/repo/base",
		}, fs)
		Expect(err).NotTo(HaveOccurred())
		vector, err := mountedBase.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		reg := New(nil, vector)
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateBase(mountedBase)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		output := path.Join(landscape.GetTargetPath(), components.DirName, directory)
		flux := readObject(fs, path.Join(output, "flux-kustomization.yaml"))
		fluxPath, _, err := unstructured.NestedString(flux.Object, "spec", "path")
		Expect(err).NotTo(HaveOccurred())
		Expect(fluxPath).To(Equal("landscapes/local/components/" + directory))
		build, err := componenttest.KustomizeFluxDir(fs, output)
		Expect(err).NotTo(HaveOccurred())
		objects := decodeObjects(build)
		Expect(objects).To(HaveLen(2))
		for _, object := range objects {
			Expect(object.GetName()).To(Equal("gardener-operator"))
		}
	})

	It("resolves discovery with a repository-root landscape target", func() {
		config, base, _ := newOptions(
			v1alpha1.ComponentConfiguration{Name: "flux"},
			v1alpha1.ComponentConfiguration{Name: "gardener-operator", TargetDirectory: "custom/operator"},
		)
		config.Repositories.Landscape.Target = "."
		landscape, err := components.NewLandscapeOptions(&generateoptions.Options{
			Options: &cmd.Options{Log: logr.Discard()}, Config: config, TargetDirPath: "/repo",
		}, base.GetFilesystem())
		Expect(err).NotTo(HaveOccurred())
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		reg := New(nil, vector)
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		fs := landscape.GetFilesystem()
		discovery := readObject(fs, "/repo/flux/glk-components.yaml")
		discoveryPath, _, err := unstructured.NestedString(discovery.Object, "spec", "path")
		Expect(err).NotTo(HaveOccurred())
		Expect(discoveryPath).To(Equal("components"))
		build, err := componenttest.KustomizeDir(fs, path.Join("/repo", discoveryPath))
		Expect(err).NotTo(HaveOccurred())
		Expect(decodeObjects(build)).To(HaveLen(1))
	})

	It("discovers manually placed external components without a configuration entry", func() {
		config, base, landscape := newOptions(
			v1alpha1.ComponentConfiguration{Name: "flux"},
		)
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		reg := New(nil, vector)
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		fs := landscape.GetFilesystem()
		const externalDirectory = "/repo/landscapes/local/components/external/team"
		const externalManifest = `apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: external-team
  namespace: flux-system
spec:
  path: workloads/external
`
		Expect(fs.MkdirAll(externalDirectory, 0700)).To(Succeed())
		Expect(fs.WriteFile(path.Join(externalDirectory, "flux-kustomization.yaml"), []byte(externalManifest), 0600)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		build, err := componenttest.KustomizeDir(fs, "/repo/landscapes/local/components")
		Expect(err).NotTo(HaveOccurred())
		Expect(decodeObjects(build)).To(ConsistOf(readObject(fs, path.Join(externalDirectory, "flux-kustomization.yaml"))))
		contents, err := fs.ReadFile(path.Join(externalDirectory, "flux-kustomization.yaml"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(contents)).To(Equal(externalManifest))
	})

	It("keeps discovery buildable when no workloads are enabled", func() {
		config, base, landscape := newOptions(v1alpha1.ComponentConfiguration{Name: "flux"})
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		reg := New(nil, vector)
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		fs := landscape.GetFilesystem()
		Expect(fs.DirExists("/repo/landscapes/local/components")).To(BeTrue())
		var kustomize struct {
			Resources []string `json:"resources"`
		}
		content, err := fs.ReadFile("/repo/landscapes/local/components/kustomization.yaml")
		Expect(err).NotTo(HaveOccurred())
		Expect(yaml.Unmarshal(content, &kustomize)).To(Succeed())
		Expect(kustomize.Resources).NotTo(BeNil())
		Expect(kustomize.Resources).To(BeEmpty())
		build, err := componenttest.KustomizeDir(fs, "/repo/landscapes/local/components")
		Expect(err).NotTo(HaveOccurred())
		Expect(decodeObjects(build)).To(BeEmpty())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
	})

	DescribeTable("rejects overrides of the components root even without Flux", func(directory string) {
		config, base, _ := newOptions(v1alpha1.ComponentConfiguration{Name: "garden", TargetDirectory: directory})
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		Expect(RegisterAllComponents(logr.Discard(), New(nil, vector), config)).To(MatchError(ContainSubstring("must name a subdirectory within components/")))
	},
		Entry("root", "."),
		Entry("normalized root", "./"),
		Entry("multiple current-directory segments", ".//./"),
	)

	It("reads custom component-local overrides relative to an absolute repository target", func() {
		_, _, landscape := newOptions()
		fs := landscape.GetFilesystem()
		const directory = "/repo/landscapes/local/components/custom"
		Expect(fs.MkdirAll(directory, 0700)).To(Succeed())
		Expect(fs.WriteFile(path.Join(directory, "component-name"), []byte("github.com/gardener/gardener"), 0600)).To(Succeed())
		Expect(fs.WriteFile(path.Join(directory, "components.yaml"), []byte(`components:
- name: github.com/gardener/gardener
  resources:
    operator:
      helmChart:
        repository: registry.example.org/custom/operator
        tag: v1.100.0
`), 0600)).To(Succeed())
		Expect(fs.WriteFile(path.Join(directory, "chart.txt.tpl"), []byte("{{ .resources.operator.helmChart.tag }}"), 0600)).To(Succeed())
		Expect(New(nil, nil).GenerateLandscape(landscape)).To(Succeed())
		content, err := fs.ReadFile(path.Join(directory, "chart.txt"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(content)).To(Equal("v1.100.0"))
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
		landscape, err := components.NewLandscapeOptions(&generateoptions.Options{
			Options: &cmd.Options{Log: logr.Discard()}, Config: config, TargetDirPath: repo,
		}, afero.Afero{Fs: afero.NewOsFs()})
		Expect(err).NotTo(HaveOccurred())
		vector, err := landscape.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		reg := New(nil, vector)
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(MatchError(ContainSubstring("contains symlink")))
		Expect(landscape.GetFilesystem().Exists(filepath.Join(repo, "landscapes/local/flux"))).To(BeFalse())
		entries, err := os.ReadDir(outside)
		Expect(err).NotTo(HaveOccurred())
		Expect(entries).To(BeEmpty())
	})

	It("does not overwrite an existing workload at the discovery root", func() {
		config, base, landscape := newOptions(v1alpha1.ComponentConfiguration{Name: "flux"})
		fs := landscape.GetFilesystem()
		const directory = "/repo/landscapes/local/components"
		const workload = "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n- garden.yaml\n"
		Expect(fs.MkdirAll(directory, 0700)).To(Succeed())
		Expect(fs.WriteFile(path.Join(directory, "kustomization.yaml"), []byte(workload), 0600)).To(Succeed())
		Expect(fs.WriteFile(path.Join(directory, "flux-kustomization.yaml"), []byte("kind: Kustomization\n"), 0600)).To(Succeed())
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		reg := New(nil, vector)
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(MatchError(ContainSubstring("components/ is reserved for Flux discovery")))
		content, err := fs.ReadFile(path.Join(directory, "kustomization.yaml"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(content)).To(Equal(workload))
		Expect(fs.DirExists("/repo/landscapes/local/flux")).To(BeFalse())
		Expect(fs.DirExists("/repo/landscapes/local/.glk")).To(BeFalse())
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

func decodeObjects(content []byte) []unstructured.Unstructured {
	GinkgoHelper()
	decoder := utilyaml.NewYAMLOrJSONDecoder(bytes.NewReader(content), 4096)
	var objects []unstructured.Unstructured
	for {
		var object unstructured.Unstructured
		err := decoder.Decode(&object)
		if err == io.EOF {
			return objects
		}
		Expect(err).NotTo(HaveOccurred())
		if len(object.Object) > 0 {
			objects = append(objects, object)
		}
	}
}
