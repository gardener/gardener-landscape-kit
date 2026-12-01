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
	"github.com/gardener/gardener-landscape-kit/pkg/cmd/generate/options"
	"github.com/gardener/gardener-landscape-kit/pkg/components"
	utilscomponentvector "github.com/gardener/gardener-landscape-kit/pkg/utils/componentvector"
)

var _ = Describe("Types", func() {
	var (
		fs     afero.Afero
		logger logr.Logger
	)

	BeforeEach(func() {
		fs = afero.Afero{Fs: afero.NewMemMapFs()}
		logger = logr.Discard()
	})

	Describe("Options", func() {
		var (
			opts         *options.Options
			componentDir string
		)

		BeforeEach(func() {
			opts = &options.Options{
				Options:       &cmd.Options{},
				TargetDirPath: "",
				Config:        &v1alpha1.LandscapeKitConfiguration{},
			}
			componentDir = ""
			v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(opts.Config)
		})

		Describe("#GetTargetPath", func() {
			It("should return the target path", func() {
				opts.TargetDirPath = "/path/to/target"

				componentOpts, err := components.NewOptions(opts, fs)

				Expect(err).NotTo(HaveOccurred())
				Expect(componentOpts.GetTargetPath()).To(Equal("/path/to/target"))
			})

			It("should return empty path when not set", func() {
				opts.TargetDirPath = ""

				componentOpts, err := components.NewOptions(opts, fs)

				Expect(err).NotTo(HaveOccurred())
				Expect(componentOpts.GetTargetPath()).To(Equal("."))
			})

			It("should return a cleaned path", func() {
				opts.TargetDirPath = "/path/to/target/../landscape"

				componentOpts, err := components.NewOptions(opts, fs)

				Expect(err).NotTo(HaveOccurred())
				Expect(componentOpts.GetTargetPath()).To(Equal("/path/to/landscape"))
			})
		})

		Describe("#GetComponentTargetDirectory", func() {
			It("uses defaults for empty overrides and cleans explicit overrides", func() {
				opts.Config.Components = []v1alpha1.ComponentConfiguration{
					{Name: "garden", TargetDirectory: "./custom//garden/"},
					{Name: "flux", TargetDirectory: ""},
				}
				componentOpts, err := components.NewOptions(opts, fs)
				Expect(err).NotTo(HaveOccurred())
				Expect(componentOpts.GetComponentTargetDirectory("garden", "components/gardener/garden")).To(Equal("custom/garden"))
				Expect(componentOpts.GetComponentTargetDirectory("flux", "flux")).To(Equal("flux"))
				Expect(componentOpts.GetComponentTargetDirectory("github", ".github")).To(Equal(".github"))
				Expect(componentOpts.GetComponentTargetDirectories()).To(Equal(map[string]string{"garden": "custom/garden"}))
				componentOpts.GetComponentTargetDirectories()["garden"] = "changed"
				Expect(componentOpts.GetComponentTargetDirectory("garden", "default")).To(Equal("custom/garden"))
			})
		})

		Describe("#GetFilesystem", func() {
			It("should return the filesystem", func() {
				componentOpts, err := components.NewOptions(opts, fs)

				Expect(err).NotTo(HaveOccurred())
				Expect(componentOpts.GetFilesystem()).To(Equal(fs))
			})
		})

		Describe("#GetLogger", func() {
			It("should return the logger", func() {
				opts.Options = &cmd.Options{
					Log: logger,
				}

				componentOpts, err := components.NewOptions(opts, fs)

				Expect(err).NotTo(HaveOccurred())
				Expect(componentOpts.GetLogger()).To(Equal(logger))
			})
		})

		Describe("#GetComponentVector", func() {
			var componentVectorFile string
			BeforeEach(func() {
				opts.TargetDirPath = "/path/to/target"
				componentVectorFile = opts.TargetDirPath + "/components.yaml"
			})

			It("should return an empty component vector when no component vector file is provided", func() {
				componentOpts, err := components.NewOptions(opts, fs)
				Expect(err).NotTo(HaveOccurred())

				componentsVector, err := componentOpts.GetComponentsVector(componentDir)
				Expect(err).NotTo(HaveOccurred())

				_, exists := componentsVector.FindComponentVersion("test-component")
				Expect(exists).To(BeFalse())
			})

			It("should return an empty component vector when config is empty", func() {
				opts.Config = &v1alpha1.LandscapeKitConfiguration{}
				v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(opts.Config)

				componentOpts, err := components.NewOptions(opts, fs)
				Expect(err).NotTo(HaveOccurred())

				componentsVector, err := componentOpts.GetComponentsVector(componentDir)
				Expect(err).NotTo(HaveOccurred())

				_, exists := componentsVector.FindComponentVersion("test-component")
				Expect(exists).To(BeFalse())
			})

			It("should return a valid component vector when a valid component vector file is provided", func() {
				componentVectorYAML := `components:
- name: github.com/gardener/gardener
  sourceRepository: https://github.com/gardener/gardener
  version: v1.134.0
- name: github.com/gardener/gardener-extension-networking-cilium
  sourceRepository: https://github.com/gardener/gardener-extension-networking-cilium
  version: v1.45.0
`
				err := fs.WriteFile(componentVectorFile, []byte(componentVectorYAML), 0644)
				Expect(err).NotTo(HaveOccurred())

				opts.Config.Repositories.Base.ComponentsFiles = []string{"components.yaml"}

				componentOpts, err := components.NewOptions(opts, fs)
				Expect(err).NotTo(HaveOccurred())

				componentsVector, err := componentOpts.GetComponentsVector(componentDir)
				Expect(err).NotTo(HaveOccurred())

				version, exists := componentsVector.FindComponentVersion("github.com/gardener/gardener")
				Expect(exists).To(BeTrue())
				Expect(version).To(Equal("v1.134.0"))

				version, exists = componentsVector.FindComponentVersion("github.com/gardener/gardener-extension-networking-cilium")
				Expect(exists).To(BeTrue())
				Expect(version).To(Equal("v1.45.0"))
			})

			It("should return an error when component vector file contains invalid YAML", func() {
				err := fs.WriteFile(componentVectorFile, []byte("invalid: yaml: content: [[["), 0644)
				Expect(err).NotTo(HaveOccurred())

				opts.Config.Repositories.Base.ComponentsFiles = []string{"components.yaml"}

				_, err = components.NewOptions(opts, fs)

				Expect(err).To(MatchError("failed to create component vector: failed to parse override component vector: error converting YAML to JSON: yaml: mapping values are not allowed in this context"))
			})

			It("should return a component vector with the specified version overriding the default when a partial file is provided", func() {
				partialVectorYAML := `components:
- name: github.com/gardener/gardener
  sourceRepository: https://github.com/gardener/gardener
  version: v9.9.9
`
				err := fs.WriteFile(componentVectorFile, []byte(partialVectorYAML), 0644)
				Expect(err).NotTo(HaveOccurred())

				opts.Config.Repositories.Base.ComponentsFiles = []string{"components.yaml"}

				componentOpts, err := components.NewOptions(opts, fs)
				Expect(err).NotTo(HaveOccurred())

				componentsVector, err := componentOpts.GetComponentsVector(componentDir)
				Expect(err).NotTo(HaveOccurred())

				version, exists := componentsVector.FindComponentVersion("github.com/gardener/gardener")
				Expect(exists).To(BeTrue())
				Expect(version).To(Equal("v9.9.9"))
			})

			It("should return the default component vector when an empty file is provided", func() {
				err := fs.WriteFile(componentVectorFile, []byte(""), 0644)
				Expect(err).NotTo(HaveOccurred())

				opts.Config.Repositories.Base.ComponentsFiles = []string{"components.yaml"}

				componentOpts, err := components.NewOptions(opts, fs)
				Expect(err).NotTo(HaveOccurred())

				componentsVector, err := componentOpts.GetComponentsVector(componentDir)
				Expect(err).NotTo(HaveOccurred())
				Expect(componentsVector).NotTo(BeNil())
			})

			It("should apply configured base overrides on top of the in-repo components.yaml", func() {
				baseYAML := `components:
- name: github.com/gardener/gardener
  sourceRepository: https://github.com/gardener/gardener
  version: v1.100.0
`
				overrideYAML := `components:
- name: github.com/gardener/gardener
  sourceRepository: https://github.com/gardener/gardener
  version: v1.999.0
`
				Expect(fs.WriteFile(componentVectorFile, []byte(baseYAML), 0644)).To(Succeed())
				Expect(fs.WriteFile("/path/to/target/extras/override.yaml", []byte(overrideYAML), 0644)).To(Succeed())
				opts.Config.Repositories.Base.ComponentsFiles = []string{"components.yaml", "extras/override.yaml"}

				componentOpts, err := components.NewOptions(opts, fs)
				Expect(err).NotTo(HaveOccurred())

				componentsVector, err := componentOpts.GetComponentsVector(componentDir)
				Expect(err).NotTo(HaveOccurred())

				version, exists := componentsVector.FindComponentVersion("github.com/gardener/gardener")
				Expect(exists).To(BeTrue())
				Expect(version).To(Equal("v1.999.0"))
			})

			It("should error when a configured override file is missing", func() {
				opts.Config.Repositories.Base.ComponentsFiles = []string{"extras/missing.yaml"}

				_, err := components.NewOptions(opts, fs)
				Expect(err).To(MatchError(ContainSubstring(`failed to read component vector override file: open /path/to/target/extras/missing.yaml: file does not exist`)))
			})

			It("should apply multiple configured components files in declared order", func() {
				firstYAML := `components:
- name: github.com/gardener/gardener
  sourceRepository: https://github.com/gardener/gardener
  version: v1.500.0
`
				secondYAML := `components:
- name: github.com/gardener/gardener
  sourceRepository: https://github.com/gardener/gardener
  version: v1.600.0
`
				Expect(fs.WriteFile("/path/to/target/first.yaml", []byte(firstYAML), 0644)).To(Succeed())
				Expect(fs.WriteFile("/path/to/target/second.yaml", []byte(secondYAML), 0644)).To(Succeed())
				opts.Config.Repositories.Base.ComponentsFiles = []string{"first.yaml", "second.yaml"}

				componentOpts, err := components.NewOptions(opts, fs)
				Expect(err).NotTo(HaveOccurred())

				componentsVector, err := componentOpts.GetComponentsVector(componentDir)
				Expect(err).NotTo(HaveOccurred())

				version, exists := componentsVector.FindComponentVersion("github.com/gardener/gardener")
				Expect(exists).To(BeTrue())
				Expect(version).To(Equal("v1.600.0"))
			})
		})

		Describe("#GetComponentsVector with local component file", func() {
			const (
				componentName   = "github.com/gardener/gardener"
				relativeCompDir = "components/gardener/garden"
			)
			var localComponentsFile string

			BeforeEach(func() {
				opts.TargetDirPath = "/path/to/target"

				globalYAML := `components:
- name: ` + componentName + `
  sourceRepository: https://github.com/gardener/gardener
  version: v1.134.0
  resources:
    image:
      ociImage:
        repository: registry.example.com/image
        tag: v1.2.3
    chart:
      ociImage:
        repository: registry.example.com/chart
        tag: v1.2.3
`
				Expect(fs.WriteFile("/path/to/target/components.yaml", []byte(globalYAML), 0644)).To(Succeed())
				opts.Config.Repositories.Base.ComponentsFiles = []string{"components.yaml"}

				// Local override files live next to the component directory.
				localComponentsFile = "/path/to/target/" + relativeCompDir + "/components.yaml"
			})

			It("should merge a local override that only patches resources onto the global entry", func() {
				localYAML := `components:
- name: ` + componentName + `
  resources:
    chart:
      ociImage:
        repository: registry.example.com/chart
        tag: v1.2.4
`
				Expect(fs.WriteFile(localComponentsFile, []byte(localYAML), 0644)).To(Succeed())

				componentOpts, err := components.NewOptions(opts, fs)
				Expect(err).NotTo(HaveOccurred())

				componentsVector, err := componentOpts.GetComponentsVector(relativeCompDir)
				Expect(err).NotTo(HaveOccurred())

				// The version is still resolved from the global entry.
				version, exists := componentsVector.FindComponentVersion(componentName)
				Expect(exists).To(BeTrue())
				Expect(version).To(Equal("v1.134.0"))

				cv := componentsVector.FindComponentVector(componentName)
				Expect(cv).NotTo(BeNil())
				Expect(cv.Resources).Should(HaveKeyWithValue("image", utilscomponentvector.ResourceData{
					OCIImage: &utilscomponentvector.OCIImage{
						Repository: new("registry.example.com/image"),
						Tag:        new("v1.2.3"),
					},
				}))
				Expect(cv.Resources).Should(HaveKeyWithValue("chart", utilscomponentvector.ResourceData{
					OCIImage: &utilscomponentvector.OCIImage{
						Repository: new("registry.example.com/chart"),
						Tag:        new("v1.2.4"),
					},
				}))
			})

			It("should return an error when the local override sets a version", func() {
				localYAML := `components:
- name: ` + componentName + `
  version: v9.9.9
`
				Expect(fs.WriteFile(localComponentsFile, []byte(localYAML), 0644)).To(Succeed())

				componentOpts, err := components.NewOptions(opts, fs)
				Expect(err).NotTo(HaveOccurred())

				_, err = componentOpts.GetComponentsVector(relativeCompDir)
				Expect(err).To(MatchError(ContainSubstring("version is not allowed")))
			})

			It("should return an error when the local override sets a sourceRepository", func() {
				localYAML := `components:
- name: ` + componentName + `
  sourceRepository: https://github.com/gardener/gardener
`
				Expect(fs.WriteFile(localComponentsFile, []byte(localYAML), 0644)).To(Succeed())

				componentOpts, err := components.NewOptions(opts, fs)
				Expect(err).NotTo(HaveOccurred())

				_, err = componentOpts.GetComponentsVector(relativeCompDir)
				Expect(err).To(MatchError(ContainSubstring("source repository is not allowed")))
			})

			It("should succeed when no local override file exists", func() {
				componentOpts, err := components.NewOptions(opts, fs)
				Expect(err).NotTo(HaveOccurred())

				componentsVector, err := componentOpts.GetComponentsVector(relativeCompDir)
				Expect(err).NotTo(HaveOccurred())

				version, exists := componentsVector.FindComponentVersion(componentName)
				Expect(exists).To(BeTrue())
				Expect(version).To(Equal("v1.134.0"))
			})
		})

		Describe("#NewOptions", func() {
			It("should create options with all fields", func() {
				opts := &options.Options{
					Options: &cmd.Options{
						Log: logger,
					},
					TargetDirPath: "/path/to/target",
					Config:        &v1alpha1.LandscapeKitConfiguration{},
				}
				v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(opts.Config)

				result, err := components.NewOptions(opts, fs)

				Expect(err).NotTo(HaveOccurred())
				Expect(result).NotTo(BeNil())
				Expect(result.GetTargetPath()).To(Equal("/path/to/target"))
				Expect(result.GetFilesystem()).To(Equal(fs))
				Expect(result.GetLogger()).To(Equal(logger))
			})
		})
	})

	Describe("LandscapeOptions", func() {
		var (
			opts         *options.Options
			componentDir string
		)

		BeforeEach(func() {
			opts = &options.Options{
				Options: &cmd.Options{},
				Config: &v1alpha1.LandscapeKitConfiguration{
					Repositories: &v1alpha1.RepositoriesConfig{
						Base: &v1alpha1.BaseRepositoryConfig{Target: "content"},
						Landscape: &v1alpha1.LandscapeRepositoryConfig{
							URL: "https://github.com/example/repo.git",
							Ref: v1alpha1.SourceRef{
								Branch: new("main"),
							},
							BaseLink: "base",
							Target:   "landscape",
						},
					},
				},
				TargetDirPath: "",
			}
			componentDir = ""
			v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(opts.Config)
		})

		Describe("#GetLandscapeURL", func() {
			It("should return the landscape repository URL", func() {
				landscapeOpts, err := components.NewLandscapeOptions(opts, fs)

				Expect(err).NotTo(HaveOccurred())
				Expect(landscapeOpts.GetLandscapeURL()).To(Equal("https://github.com/example/repo.git"))
			})
		})

		Describe("#GetLandscapeRef", func() {
			It("should return the landscape repository ref", func() {
				landscapeOpts, err := components.NewLandscapeOptions(opts, fs)

				Expect(err).NotTo(HaveOccurred())
				Expect(landscapeOpts.GetLandscapeRef()).To(Equal(opts.Config.Repositories.Landscape.Ref))
			})
		})

		Describe("#GetRelativeBasePath", func() {
			It("should return baseLink joined with base.target", func() {
				opts.Config.Repositories.Landscape.BaseLink = "./base"

				landscapeOpts, err := components.NewLandscapeOptions(opts, fs)

				Expect(err).NotTo(HaveOccurred())
				Expect(landscapeOpts.GetRelativeBasePath()).To(Equal("base/content"))
			})
		})

		Describe("#GetRelativeLandscapePath", func() {
			It("should return the landscape path", func() {
				opts.Config.Repositories.Landscape.Target = "./landscape"

				landscapeOpts, err := components.NewLandscapeOptions(opts, fs)

				Expect(err).NotTo(HaveOccurred())
				Expect(landscapeOpts.GetRelativeLandscapePath()).To(Equal("./landscape"))
			})
		})

		Describe("#GetRelativeBaseComponentPath", func() {
			It("should return the relative path from a landscape component dir to the corresponding base component dir", func() {
				opts.Config.Repositories.Landscape.Target = "landscapes/showroom"
				opts.Config.Repositories.Landscape.BaseLink = "base"

				landscapeOpts, err := components.NewLandscapeOptions(opts, fs)

				Expect(err).NotTo(HaveOccurred())
				Expect(landscapeOpts.GetRelativeBaseComponentPath("components/gardener/garden")).To(Equal("../../../../../base/content/components/gardener/garden"))
			})

			It("should handle a single-segment landscape target", func() {
				opts.Config.Repositories.Landscape.Target = "landscape"
				opts.Config.Repositories.Landscape.BaseLink = "base"

				landscapeOpts, err := components.NewLandscapeOptions(opts, fs)

				Expect(err).NotTo(HaveOccurred())
				Expect(landscapeOpts.GetRelativeBaseComponentPath("components/gardener/garden")).To(Equal("../../../../base/content/components/gardener/garden"))
			})
		})

		Describe("NewLandscapeOptions", func() {
			It("should create landscape options with all fields", func() {
				opts := &options.Options{
					Options: &cmd.Options{
						Log: logger,
					},
					TargetDirPath: "/path/to/target",
					Config: &v1alpha1.LandscapeKitConfiguration{
						Repositories: &v1alpha1.RepositoriesConfig{
							Base: &v1alpha1.BaseRepositoryConfig{Target: "./"},
							Landscape: &v1alpha1.LandscapeRepositoryConfig{
								URL: "https://github.com/example/repo.git",
								Ref: v1alpha1.SourceRef{
									Branch: new("main"),
								},
								BaseLink: "base",
								Target:   "landscape",
							},
						},
					},
				}
				v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(opts.Config)

				result, err := components.NewLandscapeOptions(opts, fs)

				Expect(err).NotTo(HaveOccurred())
				Expect(result).NotTo(BeNil())
				Expect(result.GetTargetPath()).To(Equal("/path/to/target/landscape"))
				Expect(result.GetRepoRoot()).To(Equal("/path/to/target"))
				Expect(result.GetFilesystem()).To(Equal(fs))
				Expect(result.GetLandscapeURL()).To(Equal("https://github.com/example/repo.git"))
				Expect(result.GetLandscapeRef()).To(Equal(opts.Config.Repositories.Landscape.Ref))
				Expect(result.GetRelativeBasePath()).To(Equal("base"))
				Expect(result.GetRelativeLandscapePath()).To(Equal("landscape"))
			})

			It("should collect both the base and landscape components.yaml files with the landscape one taking precedence", func() {
				opts.TargetDirPath = "/path/to/target"
				opts.Config.Repositories.Base.Target = "./baseDir"
				opts.Config.Repositories.Landscape.BaseLink = "./"
				opts.Config.Repositories.Landscape.Target = "./landscapeDir"

				baseVectorYAML := `components:
- name: github.com/gardener/gardener
  sourceRepository: https://github.com/gardener/gardener
  version: v1.100.0
- name: github.com/gardener/gardener-extension-networking-cilium
  sourceRepository: https://github.com/gardener/gardener-extension-networking-cilium
  version: v1.45.0
`
				landscapeVectorYAML := `components:
- name: github.com/gardener/gardener
  sourceRepository: https://github.com/gardener/gardener
  version: v1.200.0
`
				Expect(fs.WriteFile("/path/to/target/baseDir/components.yaml", []byte(baseVectorYAML), 0644)).To(Succeed())
				Expect(fs.WriteFile("/path/to/target/landscapeDir/components.yaml", []byte(landscapeVectorYAML), 0644)).To(Succeed())

				opts.Config.Repositories.Base.ComponentsFiles = []string{"baseDir/components.yaml"}
				opts.Config.Repositories.Landscape.ComponentsFiles = []string{"landscapeDir/components.yaml"}

				landscapeOpts, err := components.NewLandscapeOptions(opts, fs)
				Expect(err).NotTo(HaveOccurred())

				componentsVector, err := landscapeOpts.GetComponentsVector(componentDir)
				Expect(err).NotTo(HaveOccurred())

				// Landscape override wins for the shared component.
				gardenerVersion, exists := componentsVector.FindComponentVersion("github.com/gardener/gardener")
				Expect(exists).To(BeTrue())
				Expect(gardenerVersion).To(Equal("v1.200.0"))

				// Base override is still applied for components not present in the landscape override.
				ciliumVersion, exists := componentsVector.FindComponentVersion("github.com/gardener/gardener-extension-networking-cilium")
				Expect(exists).To(BeTrue())
				Expect(ciliumVersion).To(Equal("v1.45.0"))
			})

			It("should layer configured base and landscape overrides on top of the in-repo files (landscape configured override wins)", func() {
				opts.TargetDirPath = "/path/to/target"
				opts.Config.Repositories.Base.Target = "./baseDir"
				opts.Config.Repositories.Landscape.BaseLink = "./"
				opts.Config.Repositories.Landscape.Target = "./landscapeDir"

				inRepoBase := `components:
- name: github.com/gardener/gardener
  sourceRepository: https://github.com/gardener/gardener
  version: v1.100.0
`
				inRepoLandscape := `components:
- name: github.com/gardener/gardener
  sourceRepository: https://github.com/gardener/gardener
  version: v1.200.0
`
				cfgBaseOverride := `components:
- name: github.com/gardener/gardener
  sourceRepository: https://github.com/gardener/gardener
  version: v1.300.0
`
				cfgLandscapeOverride := `components:
- name: github.com/gardener/gardener
  sourceRepository: https://github.com/gardener/gardener
  version: v1.400.0
`
				Expect(fs.WriteFile("/path/to/target/baseDir/components.yaml", []byte(inRepoBase), 0644)).To(Succeed())
				Expect(fs.WriteFile("/path/to/target/landscapeDir/components.yaml", []byte(inRepoLandscape), 0644)).To(Succeed())
				Expect(fs.WriteFile("/path/to/target/baseDir/overrides/base.yaml", []byte(cfgBaseOverride), 0644)).To(Succeed())
				Expect(fs.WriteFile("/path/to/target/overrides/landscape.yaml", []byte(cfgLandscapeOverride), 0644)).To(Succeed())

				opts.Config.Repositories.Base.ComponentsFiles = []string{"baseDir/components.yaml", "baseDir/overrides/base.yaml"}
				opts.Config.Repositories.Landscape.ComponentsFiles = []string{"landscapeDir/components.yaml", "overrides/landscape.yaml"}

				landscapeOpts, err := components.NewLandscapeOptions(opts, fs)
				Expect(err).NotTo(HaveOccurred())

				componentsVector, err := landscapeOpts.GetComponentsVector(componentDir)
				Expect(err).NotTo(HaveOccurred())

				version, exists := componentsVector.FindComponentVersion("github.com/gardener/gardener")
				Expect(exists).To(BeTrue())
				Expect(version).To(Equal("v1.400.0"))
			})

			It("should error when a configured landscape override is missing", func() {
				opts.TargetDirPath = "/path/to/target"
				opts.Config.Repositories.Landscape.ComponentsFiles = []string{"overrides/missing.yaml"}

				_, err := components.NewLandscapeOptions(opts, fs)
				Expect(err).To(MatchError(ContainSubstring(`failed to read component vector override file: open /path/to/target/overrides/missing.yaml: file does not exist`)))
			})
		})
	})
})
