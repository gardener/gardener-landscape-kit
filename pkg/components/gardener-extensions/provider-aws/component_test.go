// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package aws_test

import (
	"os"

	"github.com/gardener/gardener/pkg/utils/imagevector"
	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/afero"
	"sigs.k8s.io/yaml"

	"github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	"github.com/gardener/gardener-landscape-kit/pkg/cmd"
	generateoptions "github.com/gardener/gardener-landscape-kit/pkg/cmd/generate/options"
	"github.com/gardener/gardener-landscape-kit/pkg/components"
	. "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/provider-aws"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/componentvector"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/test"
)

var _ = Describe("Component Generation", func() {
	var (
		fs           afero.Afero
		cmdOpts      *cmd.Options
		generateOpts *generateoptions.Options
	)

	BeforeEach(func() {
		fs = afero.Afero{Fs: afero.NewMemMapFs()}
		cmdOpts = &cmd.Options{Log: logr.Discard()}
		generateOpts = &generateoptions.Options{
			TargetDirPath: "/repo/baseDir",
			Options:       cmdOpts,
			Config:        &v1alpha1.LandscapeKitConfiguration{},
		}
		v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(generateOpts.Config)
	})

	Describe("#GenerateBase", func() {
		var opts components.Options

		BeforeEach(func() {
			var err error
			opts, err = components.NewOptions(generateOpts, fs)
			Expect(err).ToNot(HaveOccurred())
		})

		It("should generate the component base", func() {
			component, err := NewComponent()
			Expect(err).NotTo(HaveOccurred())
			Expect(component.GenerateBase(components.NewContext(), opts)).To(Succeed())

			content, err := fs.ReadFile("/repo/baseDir/components/gardener-extensions/provider-aws/extension.yaml")
			Expect(err).ToNot(HaveOccurred())
			Expect(string(content)).To(ContainSubstring("apiVersion: operator.gardener.cloud/v1alpha1"))
			Expect(string(content)).To(ContainSubstring("kind: Extension"))

			content, err = fs.ReadFile("/repo/baseDir/components/gardener-extensions/provider-aws/kustomization.yaml")
			Expect(err).ToNot(HaveOccurred())
			Expect(string(content)).To(ContainSubstring("- extension.yaml"))
		})
	})

	Describe("#GenerateLandscape", func() {
		BeforeEach(func() {
			generateOpts.TargetDirPath = "/repo"
			generateOpts.Config = &v1alpha1.LandscapeKitConfiguration{
				Repositories: &v1alpha1.RepositoriesConfig{
					Base: &v1alpha1.BaseRepositoryConfig{Target: "."},
					Landscape: &v1alpha1.LandscapeRepositoryConfig{
						BaseLink: "./baseDir",
						Target:   "./landscapeDir",
					},
				},
			}
			v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(generateOpts.Config)
		})

		It("should generate only the flux kustomization into the landscape dir", func() {
			component, err := NewComponent()
			Expect(err).NotTo(HaveOccurred())
			landscapeOpts, err := components.NewLandscapeOptions(generateOpts, fs)
			Expect(component.GenerateLandscape(components.NewContext(), landscapeOpts)).To(Succeed())
			Expect(err).ToNot(HaveOccurred())

			exists, err := fs.DirExists("/repo/baseDir")
			Expect(err).ToNot(HaveOccurred())
			Expect(exists).To(BeFalse())

			content, err := fs.ReadFile("/repo/landscapeDir/components/gardener-extensions/provider-aws/flux-kustomization.yaml")
			Expect(err).ToNot(HaveOccurred())
			Expect(string(content)).To(ContainSubstring(`path: "landscapeDir/components/gardener-extensions/provider-aws"`))

			content, err = fs.ReadFile("/repo/landscapeDir/components/gardener-extensions/provider-aws/kustomization.yaml")
			Expect(err).ToNot(HaveOccurred())
			Expect(string(content)).To(ContainSubstring(`- "../../../../baseDir/components/gardener-extensions/provider-aws"`))
		})

		It("should not turn a base path into an out-of-tree resource or modify an outside file", func() {
			// Without quoting, the newline adds /outside.yaml to resources and the
			// comment hides the component suffix appended to the configured path.
			generateOpts.Config.Repositories.Landscape.BaseLink = "baseDir\n- /outside.yaml\n#"
			const sentinel = "outside the generated repository\n"
			Expect(fs.WriteFile("/outside.yaml", []byte(sentinel), 0600)).To(Succeed())
			component, err := NewComponent()
			Expect(err).NotTo(HaveOccurred())
			opts, err := components.NewLandscapeOptions(generateOpts, fs)
			Expect(err).NotTo(HaveOccurred())

			// Exercise both initial generation and the three-way merge on regeneration.
			for range 2 {
				Expect(component.GenerateLandscape(components.NewContext(), opts)).To(Succeed())
				content, err := fs.ReadFile("/repo/landscapeDir/components/gardener-extensions/provider-aws/kustomization.yaml")
				Expect(err).NotTo(HaveOccurred())
				var manifest struct {
					Resources []string `json:"resources"`
				}
				Expect(yaml.Unmarshal(content, &manifest)).To(Succeed())
				Expect(manifest.Resources).To(Equal([]string{opts.GetRelativeBaseComponentPath("gardener-extensions/provider-aws")}))
				outside, err := fs.ReadFile("/outside.yaml")
				Expect(err).NotTo(HaveOccurred())
				Expect(string(outside)).To(Equal(sentinel))
			}
		})

		DescribeTable("should generate correct kustomized build output",
			func(build test.BuildComponentVectorFn, expectedFile string) {
				component, err := NewComponent()
				Expect(err).NotTo(HaveOccurred())
				optsFn, err := test.CreateComponentsVectorFile(fs, build)
				Expect(err).ToNot(HaveOccurred())
				result, err := test.KustomizeComponent(fs, component, "components/gardener-extensions/provider-aws", optsFn)
				Expect(err).ToNot(HaveOccurred())
				expected, err := os.ReadFile(expectedFile)
				Expect(err).ToNot(HaveOccurred())
				Expect(string(result)).To(Equal(string(expected)))
			},
			Entry("with plain component vector without OCM resources",
				test.NewComponentVectorFactoryBuilder("github.com/gardener/gardener-extension-provider-aws", "v1.2.3").WithDefaultResources().Build(),
				"testdata/expected-kustomize-plain.yaml"),
			Entry("with OCM component vector including helm charts and OCI images",
				test.NewComponentVectorFactoryBuilder("github.com/gardener/gardener-extension-provider-aws", "v1.2.3").
					WithImageVectorOverwrite(componentvector.ImageVectorOverwrite{
						Images: []imagevector.ImageSource{
							{
								Name: "component1",
								Ref:  new("test.repo/path/component1:v1.2.3"),
							},
						},
					}).
					WithResourcesYAML(`
admissionAwsApplication:
  helmChart:
    ref: test-repo/path/charts/gardener/extensions/admission-aws-application:v1.2.3
    imageMap:
      gardenerExtensionAdmissionAws:
        image:
          repository: test-repo/path/gardener/extensions/admission-aws
          tag: v1.2.3
admissionAwsRuntime:
  helmChart:
    ref: test-repo/path/charts/gardener/extensions/admission-aws-runtime:v1.2.3
    imageMap:
      gardenerExtensionAdmissionAws:
        image:
          repository: test-repo/path/gardener/extensions/admission-aws
          tag: v1.2.3
gardenerExtensionAdmissionAws:
  ociImage:
    ref: test-repo/path/gardener/extensions/admission-aws:v1.2.3
gardenerExtensionProviderAws:
  ociImage:
    ref: test-repo/path/gardener/extensions/provider-aws:v1.2.3
providerAws:
  helmChart:
    ref: test-repo/path/charts/gardener/extensions/provider-aws:v1.2.3
    imageMap:
      gardenerExtensionProviderAws:
        image:
          repository: test-repo/path/gardener/extensions/provider-aws
          tag: v1.2.3
`).Build(),
				"testdata/expected-kustomize-ocm.yaml"),
		)
	})
})
