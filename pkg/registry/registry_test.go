// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package registry_test

import (
	"errors"
	"path/filepath"

	"github.com/gardener/gardener/pkg/utils/test"
	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/afero"

	"github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	"github.com/gardener/gardener-landscape-kit/pkg/cmd"
	generateoptions "github.com/gardener/gardener-landscape-kit/pkg/cmd/generate/options"
	"github.com/gardener/gardener-landscape-kit/pkg/components"
	"github.com/gardener/gardener-landscape-kit/pkg/migration"
	. "github.com/gardener/gardener-landscape-kit/pkg/registry"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/componentvector"
)

var _ = Describe("Registry", func() {
	var (
		reg Interface
		log logr.Logger

		config           *v1alpha1.LandscapeKitConfiguration
		options          components.RepositoryOptions
		landscapeOptions components.RepositoryLandscapeOptions
	)

	BeforeEach(func() {
		reg = newReg(nil, nil, nil)
		log = logr.Discard()

		config = &v1alpha1.LandscapeKitConfiguration{
			Repositories: &v1alpha1.RepositoriesConfig{
				Landscape: &v1alpha1.LandscapeRepositoryConfig{},
			},
		}
		v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(config)

		var err error
		options, err = components.NewRepositoryOptions(
			&generateoptions.Options{
				Options: &cmd.Options{Log: log},
				Config:  config,
			},
			afero.Afero{Fs: afero.NewMemMapFs()},
		)
		Expect(err).NotTo(HaveOccurred())

		landscapeOptions, err = components.NewRepositoryLandscapeOptions(
			&generateoptions.Options{
				Options: &cmd.Options{Log: log},
				Config:  config,
			},
			afero.Afero{Fs: afero.NewMemMapFs()},
		)
		Expect(err).NotTo(HaveOccurred())
	})

	Describe("#RegisterComponent", func() {
		It("should register components", func() {
			mockComp1 := &mockComponent{
				name: "mockComp1",
				generateBaseFunc: func(_ components.Options) error {
					return nil
				},
			}
			mockComp2 := &mockComponent{
				name: "mockComp2",
				generateBaseFunc: func(_ components.Options) error {
					return nil
				},
			}

			Expect(reg.RegisterComponent(log, mockComp1)).To(Succeed())
			Expect(reg.RegisterComponent(log, mockComp2)).To(Succeed())

			err := reg.GenerateBase(options)
			Expect(err).NotTo(HaveOccurred())
			Expect(mockComp1.generateBaseCalled).To(BeTrue())
			Expect(mockComp2.generateBaseCalled).To(BeTrue())
		})

		It("should create the correct component context from the provided vectors", func() {
			const testComponentRef = "github.com/gardener/test-extension"

			currentYAML := []byte(`components:
- name: github.com/gardener/test-extension
  sourceRepository: https://github.com/gardener/test-extension
  version: v1.0.0
`)
			nextYAML := []byte(`components:
- name: github.com/gardener/test-extension
  sourceRepository: https://github.com/gardener/test-extension
  version: v2.0.0
`)
			currentCV, err := componentvector.NewWithOverride(currentYAML)
			Expect(err).NotTo(HaveOccurred())
			nextCV, err := componentvector.NewWithOverride(nextYAML)
			Expect(err).NotTo(HaveOccurred())

			regWithVectors := newReg(currentCV, nextCV, nil)

			var receivedCtx components.Context
			comp := &mockComponent{
				name:         "test-extension",
				componentRef: testComponentRef,
				captureCtx:   func(ctx components.Context) { receivedCtx = ctx },
			}

			Expect(regWithVectors.RegisterComponent(log, comp)).To(Succeed())
			Expect(regWithVectors.GenerateBase(options)).To(Succeed())

			Expect(receivedCtx).NotTo(BeNil())
			compCtx, err := receivedCtx.Own(comp)
			Expect(err).NotTo(HaveOccurred())
			Expect(compCtx.GetUpgradePath().CurrentVersion).To(Equal("v1.0.0"))
			Expect(compCtx.GetUpgradePath().NextVersion).To(Equal("v2.0.0"))
		})
	})

	Describe("#GenerateBase", func() {
		It("should successfully generate with no components", func() {
			err := reg.GenerateBase(options)
			Expect(err).NotTo(HaveOccurred())
		})

		It("should call GenerateBase on all registered components", func() {
			mockComp1 := &mockComponent{
				name: "mockComp1",
				generateBaseFunc: func(_ components.Options) error {
					return nil
				},
			}
			mockComp2 := &mockComponent{
				name: "mockComp2",
				generateBaseFunc: func(_ components.Options) error {
					return nil
				},
			}

			Expect(reg.RegisterComponent(log, mockComp1)).To(Succeed())
			Expect(reg.RegisterComponent(log, mockComp2)).To(Succeed())

			err := reg.GenerateBase(options)
			Expect(err).NotTo(HaveOccurred())
			Expect(mockComp1.generateBaseCalled).To(BeTrue())
			Expect(mockComp2.generateBaseCalled).To(BeTrue())
		})

		It("should pass options to components", func() {
			var receivedOpts components.Options
			mockComp := &mockComponent{
				name: "mockComp",
				generateBaseFunc: func(opts components.Options) error {
					receivedOpts = opts
					return nil
				},
			}

			Expect(reg.RegisterComponent(log, mockComp)).To(Succeed())

			err := reg.GenerateBase(options)
			Expect(err).NotTo(HaveOccurred())
			Expect(receivedOpts.GetRepoRoot()).To(Equal(options.GetRepoRoot()))
			Expect(receivedOpts.GetFilesystem()).To(Equal(options.GetFilesystem()))
			Expect(receivedOpts.GetTargetPath()).To(Equal(options.GetTargetPath()))
		})

		It("should return error if a component fails", func() {
			expectedErr := errors.New("component error")
			mockComp := &mockComponent{
				name: "mockComp",
				generateBaseFunc: func(_ components.Options) error {
					return expectedErr
				},
			}

			Expect(reg.RegisterComponent(log, mockComp)).To(Succeed())

			err := reg.GenerateBase(options)
			Expect(err).To(HaveOccurred())
			Expect(errors.Is(err, expectedErr)).To(BeTrue())
			Expect(err).To(MatchError(ContainSubstring(`generate base for component "mockComp"`)))
		})

		It("should stop at first error and not call subsequent components", func() {
			expectedErr := errors.New("first component error")
			mockComp1 := &mockComponent{
				name: "mockComp1",
				generateBaseFunc: func(_ components.Options) error {
					return expectedErr
				},
			}
			mockComp2 := &mockComponent{
				name: "mockComp2",
				generateBaseFunc: func(_ components.Options) error {
					return nil
				},
			}

			Expect(reg.RegisterComponent(log, mockComp1)).To(Succeed())
			Expect(reg.RegisterComponent(log, mockComp2)).To(Succeed())

			err := reg.GenerateBase(options)
			Expect(errors.Is(err, expectedErr)).To(BeTrue())
			Expect(mockComp1.generateBaseCalled).To(BeTrue())
			Expect(mockComp2.generateBaseCalled).To(BeFalse())
		})
	})

	Describe("GenerateLandscape", func() {
		It("should successfully generate with no components", func() {
			err := reg.GenerateLandscape(landscapeOptions)
			Expect(err).NotTo(HaveOccurred())
		})

		It("should call GenerateLandscape on all registered components", func() {
			mockComp1 := &mockComponent{
				name: "mockComp1",
				generateLandscapeFunc: func(_ components.LandscapeOptions) error {
					return nil
				},
			}
			mockComp2 := &mockComponent{
				name: "mockComp2",
				generateLandscapeFunc: func(_ components.LandscapeOptions) error {
					return nil
				},
			}

			Expect(reg.RegisterComponent(log, mockComp1)).To(Succeed())
			Expect(reg.RegisterComponent(log, mockComp2)).To(Succeed())

			err := reg.GenerateLandscape(landscapeOptions)
			Expect(err).NotTo(HaveOccurred())
			Expect(mockComp1.generateLandscapeCalled).To(BeTrue())
			Expect(mockComp2.generateLandscapeCalled).To(BeTrue())
		})

		It("should pass options to components", func() {
			var receivedOpts components.LandscapeOptions
			mockComp := &mockComponent{
				name: "mockComp",
				generateLandscapeFunc: func(opts components.LandscapeOptions) error {
					receivedOpts = opts
					return nil
				},
			}

			Expect(reg.RegisterComponent(log, mockComp)).To(Succeed())

			err := reg.GenerateLandscape(landscapeOptions)
			Expect(err).NotTo(HaveOccurred())
			Expect(receivedOpts.GetRepoRoot()).To(Equal(landscapeOptions.GetRepoRoot()))
			Expect(receivedOpts.GetFilesystem()).To(Equal(landscapeOptions.GetFilesystem()))
			Expect(receivedOpts.GetLandscapeURL()).To(Equal(landscapeOptions.GetLandscapeURL()))
		})

		It("should return error if a component fails", func() {
			expectedErr := errors.New("landscape component error")
			mockComp := &mockComponent{
				name: "mockComp",
				generateLandscapeFunc: func(_ components.LandscapeOptions) error {
					return expectedErr
				},
			}

			Expect(reg.RegisterComponent(log, mockComp)).To(Succeed())

			err := reg.GenerateLandscape(landscapeOptions)
			Expect(err).To(HaveOccurred())
			Expect(errors.Is(err, expectedErr)).To(BeTrue())
			Expect(err).To(MatchError(ContainSubstring(`generate landscape for component "mockComp"`)))
		})

		It("should stop at first error and not call subsequent components", func() {
			expectedErr := errors.New("first landscape component error")
			mockComp1 := &mockComponent{
				name: "mockComp1",
				generateLandscapeFunc: func(_ components.LandscapeOptions) error {
					return expectedErr
				},
			}
			mockComp2 := &mockComponent{
				name: "mockComp2",
				generateLandscapeFunc: func(_ components.LandscapeOptions) error {
					return nil
				},
			}

			Expect(reg.RegisterComponent(logr.Discard(), mockComp1)).To(Succeed())
			Expect(reg.RegisterComponent(logr.Discard(), mockComp2)).To(Succeed())

			err := reg.GenerateLandscape(landscapeOptions)
			Expect(errors.Is(err, expectedErr)).To(BeTrue())
			Expect(mockComp1.generateLandscapeCalled).To(BeTrue())
			Expect(mockComp2.generateLandscapeCalled).To(BeFalse())
		})

		It("should successfully find a custom component override in a custom component", func() {
			fs := landscapeOptions.GetFilesystem()

			Expect(fs.WriteFile("components.yaml", []byte(`components:
- name: mockComp1
  sourceRepository: https://example.com/mockComp1
  version: v1.0.0`), 0777)).To(Succeed())
			config.Repositories.Landscape.ComponentsFiles = []string{"components.yaml"}
			var err error
			landscapeOptions, err = components.NewRepositoryLandscapeOptions(
				&generateoptions.Options{
					Options: &cmd.Options{Log: log},
					Config:  config,
				},
				afero.Afero{Fs: fs},
			)
			Expect(err).NotTo(HaveOccurred())

			Expect(fs.WriteFile("components/custom/components.yaml", []byte(`components:
- name: mockComp1
  resources:
    chart:
      ociImage:
        repository: my-registry.example.com/charts/mockComp1
        tag: v1.2.3`), 0777)).To(Succeed())
			Expect(fs.WriteFile("components/custom/component-name", []byte("mockComp1"), 0777)).To(Succeed())
			Expect(fs.WriteFile("components/custom/file.tpl", []byte("{{ .resources.chart.ociImage.tag }}"), 0777)).To(Succeed())

			err = reg.GenerateLandscape(landscapeOptions)
			Expect(err).NotTo(HaveOccurred())

			generatedContents, err := fs.ReadFile("components/custom/file")
			Expect(err).NotTo(HaveOccurred())
			Expect(generatedContents).To(Equal([]byte("v1.2.3")))
		})
	})

	Describe("Integration", func() {
		DescribeTable("should resolve custom component overrides with non-default targets", func(repoRoot string, generateLandscape bool) {
			fs := afero.Afero{Fs: afero.NewMemMapFs()}
			config.Repositories.Base.Target = "./base"
			config.Repositories.Base.ComponentsFiles = []string{"./components.yaml", "./components-2.yaml"}
			config.Repositories.Landscape.Target = "./landscape"
			config.Repositories.Landscape.BaseLink = "./"
			Expect(fs.WriteFile(filepath.Join(repoRoot, "components.yaml"), []byte(`components:
- name: mockComp1
  sourceRepository: https://example.com/mockComp1
  version: v1.0.0
  resources:
    chart:
      ociImage:
        repository: my-registry.example.com/charts/mockComp1
        tag: v1.0.0`), 0644)).To(Succeed())
			Expect(fs.WriteFile(filepath.Join(repoRoot, "components-2.yaml"), []byte(`components:
- name: mockComp1
  version: v1.1.0`), 0644)).To(Succeed())

			opts := &generateoptions.Options{
				Options:       &cmd.Options{Log: log},
				Config:        config,
				TargetDirPath: repoRoot,
			}
			target := config.Repositories.Base.Target
			if generateLandscape {
				target = config.Repositories.Landscape.Target
			}
			componentDir := filepath.Join(repoRoot, target, "components/virtual-garden/soil")
			Expect(fs.WriteFile(filepath.Join(componentDir, "components.yaml"), []byte(`components:
- name: mockComp1
  resources:
    chart:
      ociImage:
        repository: my-registry.example.com/charts/mockComp1
        tag: v1.2.3`), 0644)).To(Succeed())
			Expect(fs.WriteFile(filepath.Join(componentDir, CustomComponentNameFilename), []byte("mockComp1"), 0644)).To(Succeed())
			Expect(fs.WriteFile(filepath.Join(componentDir, "file.tpl"), []byte("{{ .version }} {{ .resources.chart.ociImage.tag }}"), 0644)).To(Succeed())

			if generateLandscape {
				componentOpts, err := components.NewRepositoryLandscapeOptions(opts, fs)
				Expect(err).NotTo(HaveOccurred())
				Expect(reg.GenerateLandscape(componentOpts)).To(Succeed())
			} else {
				componentOpts, err := components.NewRepositoryOptions(opts, fs)
				Expect(err).NotTo(HaveOccurred())
				Expect(reg.GenerateBase(componentOpts)).To(Succeed())
			}

			generatedContents, err := fs.ReadFile(filepath.Join(componentDir, "file"))
			Expect(err).NotTo(HaveOccurred())
			Expect(string(generatedContents)).To(Equal("v1.1.0 v1.2.3"))
		},
			Entry("landscape in the current directory", "", true),
			Entry("landscape in a relative repository root", "./repo", true),
			Entry("landscape in an absolute repository root", "/repo", true),
			Entry("base in the current directory", "", false),
			Entry("base in a relative repository root", "./repo", false),
			Entry("base in an absolute repository root", "/repo", false),
		)

		It("should work with components that implement both GenerateBase and GenerateLandscape", func() {
			mockComp := &mockComponent{
				name: "mockComp",
				generateBaseFunc: func(_ components.Options) error {
					return nil
				},
				generateLandscapeFunc: func(_ components.LandscapeOptions) error {
					return nil
				},
			}

			Expect(reg.RegisterComponent(logr.Discard(), mockComp)).To(Succeed())

			err := reg.GenerateBase(options)
			Expect(err).NotTo(HaveOccurred())
			Expect(mockComp.generateBaseCalled).To(BeTrue())

			err = reg.GenerateLandscape(landscapeOptions)
			Expect(err).NotTo(HaveOccurred())
			Expect(mockComp.generateLandscapeCalled).To(BeTrue())
		})

		It("should maintain component order during generation", func() {
			callOrder := []string{}

			mockComp1 := &mockComponent{
				name: "mockComp1",
				generateBaseFunc: func(_ components.Options) error {
					callOrder = append(callOrder, "comp1-base")
					return nil
				},
			}
			mockComp2 := &mockComponent{
				name: "mockComp2",
				generateBaseFunc: func(_ components.Options) error {
					callOrder = append(callOrder, "comp2-base")
					return nil
				},
			}
			mockComp3 := &mockComponent{
				name: "mockComp3",
				generateBaseFunc: func(_ components.Options) error {
					callOrder = append(callOrder, "comp3-base")
					return nil
				},
			}

			Expect(reg.RegisterComponent(logr.Discard(), mockComp1)).To(Succeed())
			Expect(reg.RegisterComponent(logr.Discard(), mockComp2)).To(Succeed())
			Expect(reg.RegisterComponent(logr.Discard(), mockComp3)).To(Succeed())

			err := reg.GenerateBase(options)
			Expect(err).NotTo(HaveOccurred())
			Expect(callOrder).To(Equal([]string{"comp1-base", "comp2-base", "comp3-base"}))
		})

		It("should supply resolved paths for component defaults and repository-root origins", func() {
			cfg := &v1alpha1.LandscapeKitConfiguration{
				Repositories: &v1alpha1.RepositoriesConfig{
					Base:      &v1alpha1.BaseRepositoryConfig{Target: "content"},
					Landscape: &v1alpha1.LandscapeRepositoryConfig{URL: "https://example.org/landscape", BaseLink: "base", Target: "landscapes/local"},
				},
			}
			v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(cfg)
			fs := afero.Afero{Fs: afero.NewMemMapFs()}
			Expect(fs.MkdirAll("/repo/content", 0700)).To(Succeed())
			Expect(fs.MkdirAll("/repo/landscapes/local", 0700)).To(Succeed())
			generateOpts := &generateoptions.Options{Options: &cmd.Options{Log: logr.Discard()}, Config: cfg, TargetDirPath: "/repo"}
			base, err := components.NewRepositoryOptions(generateOpts, fs)
			Expect(err).NotTo(HaveOccurred())
			landscape, err := components.NewRepositoryLandscapeOptions(generateOpts, fs)
			Expect(err).NotTo(HaveOccurred())

			var receivedBase, receivedRootBase components.Options
			var receivedLandscape, receivedRootLandscape components.LandscapeOptions
			example := &mockComponent{
				metadata:              &components.Metadata{Name: "example", Directory: "$TARGET_DIR/custom/default"},
				generateBaseFunc:      func(opts components.Options) error { receivedBase = opts; return nil },
				generateLandscapeFunc: func(opts components.LandscapeOptions) error { receivedLandscape = opts; return nil },
			}
			root := &mockComponent{
				metadata:              &components.Metadata{Name: "root", Directory: "$REPO_ROOT/tooling"},
				generateBaseFunc:      func(opts components.Options) error { receivedRootBase = opts; return nil },
				generateLandscapeFunc: func(opts components.LandscapeOptions) error { receivedRootLandscape = opts; return nil },
			}

			Expect(reg.RegisterComponent(logr.Discard(), example)).To(Succeed())
			Expect(reg.RegisterComponent(logr.Discard(), root)).To(Succeed())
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

	Describe("#RegisterAllComponents", func() {
		var (
			mockComp1, mockComp2, mockComp3 *mockComponent

			mockComponents []func() (components.Interface, error)
		)

		BeforeEach(func() {
			mockComp1 = &mockComponent{
				name: "mockComp1",
				generateBaseFunc: func(_ components.Options) error {
					return nil
				},
			}

			mockComp2 = &mockComponent{
				name: "mockComp2",
				generateBaseFunc: func(_ components.Options) error {
					return nil
				},
			}

			mockComp3 = &mockComponent{
				name: "mockComp3",
				generateBaseFunc: func(_ components.Options) error {
					return nil
				},
			}

			mockComponents = []func() (components.Interface, error){
				func() (components.Interface, error) {
					return mockComp1, nil
				},
				func() (components.Interface, error) {
					return mockComp2, nil
				},
				func() (components.Interface, error) {
					return mockComp3, nil
				},
			}

			DeferCleanup(test.WithVars(&ComponentList, mockComponents))
		})

		It("should register no components when Components is nil (omitted)", func() {
			// omitted -> same as empty list -> no components registered
			config.Components = nil

			Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
			Expect(reg.GenerateBase(options)).To(Succeed())

			Expect(mockComp1.generateBaseCalled).To(BeFalse())
			Expect(mockComp2.generateBaseCalled).To(BeFalse())
			Expect(mockComp3.generateBaseCalled).To(BeFalse())
		})

		It("should register no components when Components is an explicit empty list", func() {
			config.Components = []v1alpha1.ComponentConfiguration{}

			Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
			Expect(reg.GenerateBase(options)).To(Succeed())

			Expect(mockComp1.generateBaseCalled).To(BeFalse())
			Expect(mockComp2.generateBaseCalled).To(BeFalse())
			Expect(mockComp3.generateBaseCalled).To(BeFalse())
		})

		It("should register only listed components", func() {
			config.Components = []v1alpha1.ComponentConfiguration{
				{Name: "mockComp2"},
				{Name: "mockComp3"},
			}

			Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
			Expect(reg.GenerateBase(options)).To(Succeed())

			Expect(mockComp1.generateBaseCalled).To(BeFalse())
			Expect(mockComp2.generateBaseCalled).To(BeTrue())
			Expect(mockComp3.generateBaseCalled).To(BeTrue())
		})

		It("should return an error if an unknown component name is listed", func() {
			config.Components = []v1alpha1.ComponentConfiguration{
				{Name: "unknown"},
				{Name: "mockComp1"},
				{Name: "unknown2"},
			}

			Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(MatchError(And(
				ContainSubstring(`configuration contains invalid component names`),
				ContainSubstring(`unknown`),
				ContainSubstring(`unknown2`),
				ContainSubstring(`available component names are: mockComp1, mockComp2, mockComp3`),
			)))
		})
		It("should succeed when config is nil", func() {
			Expect(RegisterAllComponents(logr.Discard(), reg, nil)).To((Succeed()))
		})
	})
})

// mockComponent is a test helper that implements components.Interface
type mockComponent struct {
	name                    string
	metadata                *components.Metadata
	componentRef            string
	captureCtx              func(components.Context)
	generateBaseCalled      bool
	generateLandscapeCalled bool

	generateBaseFunc      func(components.Options) error
	generateLandscapeFunc func(components.LandscapeOptions) error
}

func (m *mockComponent) GetComponentMetadata() *components.Metadata {
	if m.metadata != nil {
		return m.metadata
	}
	meta := &components.Metadata{Name: m.name}
	if m.componentRef != "" {
		meta.ComponentRef = &components.ComponentRef{Name: m.componentRef, MinVersion: "v2.0.0"}
	}
	return meta
}

func (m *mockComponent) GenerateBase(ctx components.Context, opts components.Options) error {
	m.generateBaseCalled = true
	if m.captureCtx != nil {
		m.captureCtx(ctx)
	}
	if m.generateBaseFunc != nil {
		return m.generateBaseFunc(opts)
	}
	return nil
}

func (m *mockComponent) GenerateLandscape(ctx components.Context, opts components.LandscapeOptions) error {
	m.generateLandscapeCalled = true
	if m.captureCtx != nil {
		m.captureCtx(ctx)
	}
	if m.generateLandscapeFunc != nil {
		return m.generateLandscapeFunc(opts)
	}
	return nil
}

func newReg(current, next componentvector.Interface, registrations []migration.Registration) Interface {
	GinkgoHelper()
	reg, err := New(current, next, registrations)
	Expect(err).NotTo(HaveOccurred())
	Expect(reg).NotTo(BeNil())
	return reg
}
