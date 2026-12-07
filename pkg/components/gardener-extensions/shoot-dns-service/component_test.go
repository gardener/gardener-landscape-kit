// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package dnsservice_test

import (
	"os"

	"github.com/gardener/gardener/pkg/utils/imagevector"
	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/afero"

	"github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	"github.com/gardener/gardener-landscape-kit/pkg/cmd"
	generateoptions "github.com/gardener/gardener-landscape-kit/pkg/cmd/generate/options"
	"github.com/gardener/gardener-landscape-kit/pkg/components"
	. "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/shoot-dns-service"
	componenttest "github.com/gardener/gardener-landscape-kit/pkg/components/test"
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

			content, err := fs.ReadFile("/repo/baseDir/components/gardener-extensions/shoot-dns-service/extension.yaml")
			Expect(err).ToNot(HaveOccurred())
			Expect(string(content)).To(ContainSubstring("apiVersion: operator.gardener.cloud/v1alpha1"))
			Expect(string(content)).To(ContainSubstring("kind: Extension"))

			content, err = fs.ReadFile("/repo/baseDir/components/gardener-extensions/shoot-dns-service/kustomization.yaml")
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

		It("generates landscape manifests without writing to the base repository", func() {
			component, err := NewComponent()
			Expect(err).NotTo(HaveOccurred())
			landscapeOpts, err := components.NewLandscapeOptions(generateOpts, fs)
			Expect(component.GenerateLandscape(components.NewContext(), componenttest.LandscapeOptions(component, landscapeOpts))).To(Succeed())
			Expect(err).ToNot(HaveOccurred())

			exists, err := fs.DirExists("/repo/baseDir")
			Expect(err).ToNot(HaveOccurred())
			Expect(exists).To(BeFalse())

			content, err := fs.ReadFile("/repo/landscapeDir/components/gardener-extensions/shoot-dns-service/flux-kustomization.yaml")
			Expect(err).ToNot(HaveOccurred())
			Expect(string(content)).To(ContainSubstring(`path: "landscapeDir/components/gardener-extensions/shoot-dns-service"`))

			content, err = fs.ReadFile("/repo/landscapeDir/components/gardener-extensions/shoot-dns-service/kustomization.yaml")
			Expect(err).ToNot(HaveOccurred())
			Expect(string(content)).To(ContainSubstring(`- "../../../../baseDir/components/gardener-extensions/shoot-dns-service"`))
		})

		DescribeTable("should generate correct kustomized build output",
			func(build test.BuildComponentVectorFn, expectedFile string) {
				component, err := NewComponent()
				Expect(err).NotTo(HaveOccurred())
				optsFn, err := test.CreateComponentsVectorFile(fs, build)
				Expect(err).ToNot(HaveOccurred())
				result, err := test.KustomizeComponent(fs, component, "components/gardener-extensions/shoot-dns-service", optsFn)
				Expect(err).ToNot(HaveOccurred())
				expected, err := os.ReadFile(expectedFile)
				Expect(err).ToNot(HaveOccurred())
				Expect(string(result)).To(Equal(string(expected)))
			},
			Entry("with plain component vector without OCM resources",
				test.NewComponentVectorFactoryBuilder("github.com/gardener/gardener-extension-shoot-dns-service", "v1.2.3").WithDefaultResources().Build(),
				"testdata/expected-kustomize-plain.yaml"),
			Entry("with OCM component vector including helm charts and OCI images",
				test.NewComponentVectorFactoryBuilder("github.com/gardener/gardener-extension-shoot-dns-service", "v1.2.3").
					WithImageVectorOverwrite(componentvector.ImageVectorOverwrite{
						Images: []imagevector.ImageSource{
							{
								Name: "dns-controller-manager",
								Ref:  new("test.repo/path/dns-controller-manager:v4.5.6"),
							},
						},
					}).
					WithResourcesYAML(`
shootDnsServiceAdmissionApplication:
  helmChart:
    ref: test-repo/path/charts/gardener/extensions/shoot-dns-service-admission-application:v1.2.3
shootDnsServiceAdmissionRuntime:
  helmChart:
    ref: test-repo/path/charts/gardener/extensions/shoot-dns-service-admission-runtime:v1.2.3
    imageMap:
      gardenerExtensionAdmissionShootDnsService:
        image:
          repository: test-repo/path/gardener/extensions/shoot-dns-service-admission
          tag: v1.2.3
gardenerExtensionShootDnsServiceAdmission:
  ociImage:
    ref: test-repo/path/gardener/extensions/shoot-dns-service-admission:v1.2.3
shootDnsService:
  helmChart:
    ref: test-repo/path/charts/gardener/extensions/shoot-dns-service:v1.2.3
    imageMap:
      gardenerExtensionShootDnsService:
        image:
          repository: test-repo/path/gardener/extensions/shoot-dns-service
          tag: v1.2.3
`).Build(),
				"testdata/expected-kustomize-ocm.yaml"),
		)
	})
})
