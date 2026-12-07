// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package operator_test

import (
	"os"

	gardenerimagevector "github.com/gardener/gardener/imagevector"
	"github.com/gardener/gardener/pkg/utils/imagevector"
	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/format"
	"github.com/spf13/afero"
	"sigs.k8s.io/yaml"

	"github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	"github.com/gardener/gardener-landscape-kit/pkg/cmd"
	generateoptions "github.com/gardener/gardener-landscape-kit/pkg/cmd/generate/options"
	"github.com/gardener/gardener-landscape-kit/pkg/components"
	. "github.com/gardener/gardener-landscape-kit/pkg/components/gardener/operator"
	componenttest "github.com/gardener/gardener-landscape-kit/pkg/components/test"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/componentvector"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/test"
)

var _ = Describe("Component Generation", func() {
	var (
		fs           afero.Afero
		cmdOpts      *cmd.Options
		generateOpts *generateoptions.Options
		component    components.Interface
	)

	BeforeEach(func() {
		format.CharactersAroundMismatchToInclude = 100
		fs = afero.Afero{Fs: afero.NewMemMapFs()}
		cmdOpts = &cmd.Options{Log: logr.Discard()}
		generateOpts = &generateoptions.Options{
			TargetDirPath: "/repo/baseDir",
			Options:       cmdOpts,
			Config:        &v1alpha1.LandscapeKitConfiguration{},
		}
		v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(generateOpts.Config)

		var err error
		component, err = NewComponent()
		Expect(err).NotTo(HaveOccurred())
	})

	Describe("#GenerateBase", func() {
		var opts components.RepositoryOptions

		BeforeEach(func() {
			var err error
			opts, err = components.NewOptions(generateOpts, fs)
			Expect(err).ToNot(HaveOccurred())
		})

		It("should generate the component base", func() {
			component, err := NewComponent()
			Expect(err).NotTo(HaveOccurred())
			Expect(component.GenerateBase(components.NewContext(), componenttest.Options(component, opts))).To(Succeed())

			for _, file := range []string{
				"/repo/baseDir/.glk/defaults/components/gardener/operator/oci-repository.yaml",
				"/repo/baseDir/components/gardener/operator/oci-repository.yaml",
			} {
				content, err := fs.ReadFile(file)
				Expect(err).ToNot(HaveOccurred())
				Expect(string(content)).To(ContainSubstring("OCIRepository"))
			}

			for _, file := range []string{
				"/repo/baseDir/.glk/defaults/components/gardener/operator/helm-release.yaml",
				"/repo/baseDir/components/gardener/operator/helm-release.yaml",
			} {
				content, err := fs.ReadFile(file)
				Expect(err).ToNot(HaveOccurred())
				Expect(string(content)).To(ContainSubstring("HelmRelease"))
			}

			content, err := fs.ReadFile("/repo/baseDir/components/gardener/operator/kustomization.yaml")
			Expect(err).ToNot(HaveOccurred())
			Expect(string(content)).To(And(
				ContainSubstring("- oci-repository.yaml"),
				ContainSubstring("- helm-release.yaml"),
			))
		})
	})

	Describe("#GenerateLandscape", func() {
		generateImageVectorOverwrite := func(cfgFn ...func(*v1alpha1.LandscapeKitConfiguration)) imagevector.ImageVector {
			_, err := test.KustomizeComponent(fs, component, "components/gardener/operator", cfgFn...)
			Expect(err).NotTo(HaveOccurred())
			content, err := fs.ReadFile("/repo/landscapeDir/components/gardener/operator/helm-release.yaml")
			Expect(err).NotTo(HaveOccurred())
			var release struct {
				Spec struct {
					Values struct {
						ImageVectorOverwrite string `json:"imageVectorOverwrite"`
					} `json:"values"`
				} `json:"spec"`
			}
			Expect(yaml.Unmarshal(content, &release)).To(Succeed())
			vector, _, err := imagevector.Read([]byte(release.Spec.Values.ImageVectorOverwrite))
			Expect(err).NotTo(HaveOccurred())
			return vector
		}

		BeforeEach(func() {
			generateOpts.TargetDirPath = "/repo"
			generateOpts.Config = &v1alpha1.LandscapeKitConfiguration{
				Repositories: &v1alpha1.RepositoriesConfig{
					Base: &v1alpha1.BaseRepositoryConfig{Target: "./"},
					Landscape: &v1alpha1.LandscapeRepositoryConfig{
						BaseLink: "./baseDir",
						Target:   "./landscapeDir",
					},
				},
			}
			v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(generateOpts.Config)
		})

		It("generates landscape manifests without writing to the base repository", func() {
			landscapeOpts, err := components.NewLandscapeOptions(generateOpts, fs)
			Expect(err).ToNot(HaveOccurred())
			Expect(component.GenerateLandscape(components.NewContext(), componenttest.LandscapeOptions(component, landscapeOpts))).To(Succeed())

			exists, err := fs.DirExists("/repo/baseDir")
			Expect(err).ToNot(HaveOccurred())
			Expect(exists).To(BeFalse())

			content, err := fs.ReadFile("/repo/landscapeDir/components/gardener/operator/flux-kustomization.yaml")
			Expect(err).ToNot(HaveOccurred())
			Expect(string(content)).To(ContainSubstring(`path: "landscapeDir/components/gardener/operator"`))

			content, err = fs.ReadFile("/repo/landscapeDir/components/gardener/operator/kustomization.yaml")
			Expect(err).ToNot(HaveOccurred())
			Expect(string(content)).To(ContainSubstring(`- "../../../../baseDir/components/gardener/operator"`))
		})

		// TODO(LucaBernstein): Remove this test together with the Istio repository overrides in componentvector/components.yaml once the supported Gardener versions use Docker Hub by default.
		It("should use Docker Hub for Istio while retaining Gardener's image tags", func() {
			vector := generateImageVectorOverwrite()
			Expect(vector).To(HaveLen(2))
			merged := imagevector.MergeImageVectors(gardenerimagevector.Containers(), vector)
			for name, repository := range map[string]string{
				"istio-istiod": "docker.io/istio/pilot",
				"istio-proxy":  "docker.io/istio/proxyv2",
			} {
				original, err := gardenerimagevector.Containers().FindImage(name)
				Expect(err).NotTo(HaveOccurred())
				image, err := merged.FindImage(name)
				Expect(err).NotTo(HaveOccurred())
				Expect(image.Repository).To(HaveValue(Equal(repository)))
				Expect(image.Tag).To(Equal(original.Tag))
			}
		})

		It("should preserve custom Istio image mappings", func() {
			optsFn, err := test.CreateComponentsVectorFile(fs,
				test.NewComponentVectorFactoryBuilder("github.com/gardener/gardener", "v1.2.3").
					WithImageVectorOverwrite(componentvector.ImageVectorOverwrite{
						Images: []imagevector.ImageSource{
							{Name: "istio-istiod", Ref: new("private.registry/istio/pilot@sha256:abc")},
							{Name: "istio-proxy", Repository: new("private.registry/istio/proxyv2"), Tag: new("custom")},
						},
					}).Build())
			Expect(err).NotTo(HaveOccurred())
			vector := generateImageVectorOverwrite(optsFn)
			Expect(vector).To(HaveLen(2))
			image, err := vector.FindImage("istio-istiod")
			Expect(err).NotTo(HaveOccurred())
			Expect(image.String()).To(Equal("private.registry/istio/pilot@sha256:abc"))
			image, err = vector.FindImage("istio-proxy")
			Expect(err).NotTo(HaveOccurred())
			Expect(image.String()).To(Equal("private.registry/istio/proxyv2:custom"))
		})

		DescribeTable("should generate correct kustomized build output",
			func(build test.BuildComponentVectorFn, expectedFile string) {
				optsFn, err := test.CreateComponentsVectorFile(fs, build)
				Expect(err).ToNot(HaveOccurred())
				result, err := test.KustomizeComponent(fs, component, "components/gardener/operator", optsFn)
				Expect(err).ToNot(HaveOccurred())
				expected, err := os.ReadFile(expectedFile)
				Expect(err).ToNot(HaveOccurred())
				Expect(string(result)).To(Equal(string(expected)))
			},
			Entry("with plain component vector without OCM resources",
				test.NewComponentVectorFactoryBuilder("github.com/gardener/gardener", "v1.2.3").Build(),
				"testdata/expected-kustomize-plain.yaml"),
			Entry("with plain component vector without OCM resources with digest instead of tag",
				test.NewComponentVectorFactoryBuilder("github.com/gardener/gardener", "sha256:c591748673e0b1d734a41300440ab2c32043a916dc3e2e0636c0e1a9dcbf9d41").Build(),
				"testdata/expected-kustomize-plain-digest.yaml"),
			Entry("with OCM component vector including helm charts and OCI images",
				test.NewComponentVectorFactoryBuilder("github.com/gardener/gardener", "v1.2.3").
					WithImageVectorOverwrite(componentvector.ImageVectorOverwrite{
						Images: []imagevector.ImageSource{
							{
								Name: "component1",
								Ref:  new("test.repo/path/component1:v1.2.3"),
							},
						},
					}).
					WithComponentImageVectorOverwrites(componentvector.ComponentImageVectorOverwrites{
						Components: []componentvector.ComponentImageVectorOverwrite{
							{
								Name: "etcd-druid",
								ImageVectorOverwrite: componentvector.ImageVectorOverwrite{
									Images: []imagevector.ImageSource{
										{
											Name: "component2",
											Ref:  new("test.repo/path/component2:v1.2.3"),
										},
									},
								},
							},
						},
					}).
					WithResourcesYAML(`
operator:
  helmChart:
    ref: test.repo/path/charts/gardener/operator:v1.2.3
    imagemap:
      operator:
        image:
          repository: test.repo/path/gardener/operator
          tag: v1.2.3
  ociImage:
    ref: test.repo/path/gardener/operator:v1.2.3
`).Build(),
				"testdata/expected-kustomize-ocm.yaml"),
			Entry("with OCM component vector including helm charts and OCI images and digest",
				test.NewComponentVectorFactoryBuilder("github.com/gardener/gardener", "sha256:c591748673e0b1d734a41300440ab2c32043a916dc3e2e0636c0e1a9dcbf9d41").
					WithImageVectorOverwrite(componentvector.ImageVectorOverwrite{
						Images: []imagevector.ImageSource{
							{
								Name: "component1",
								Ref:  new("test.repo/path/component1:v1.2.3"),
							},
						},
					}).
					WithComponentImageVectorOverwrites(componentvector.ComponentImageVectorOverwrites{
						Components: []componentvector.ComponentImageVectorOverwrite{
							{
								Name: "etcd-druid",
								ImageVectorOverwrite: componentvector.ImageVectorOverwrite{
									Images: []imagevector.ImageSource{
										{
											Name: "component2",
											Ref:  new("test.repo/path/component2:v1.2.3"),
										},
									},
								},
							},
						},
					}).
					WithResourcesYAML(`
operator:
  helmChart:
    ref: test.repo/path/charts/gardener/operator@sha256:c591748673e0b1d734a41300440ab2c32043a916dc3e2e0636c0e1a9dcbf9d41
    imagemap:
      operator:
        image:
          repository: test.repo/path/gardener/operator
          digest: sha256:c591748673e0b1d734a41300440ab2c32043a916dc3e2e0636c0e1a9dcbf9d41
  ociImage:
    ref: test.repo/path/gardener/operator:v1.2.3
`).Build(),
				"testdata/expected-kustomize-ocm-digest.yaml"),
		)
	})
})
