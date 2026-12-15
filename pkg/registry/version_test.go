// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package registry_test

import (
	"strings"

	"github.com/go-logr/logr"
	"github.com/go-logr/logr/funcr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/afero"

	defaultvector "github.com/gardener/gardener-landscape-kit/componentvector"
	"github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	"github.com/gardener/gardener-landscape-kit/pkg/cmd"
	generateoptions "github.com/gardener/gardener-landscape-kit/pkg/cmd/generate/options"
	"github.com/gardener/gardener-landscape-kit/pkg/components"
	"github.com/gardener/gardener-landscape-kit/pkg/migration"
	"github.com/gardener/gardener-landscape-kit/pkg/registry"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/componentvector"
)

var _ = Describe("Component version preflight", func() {
	It("accepts the embedded vector for every built-in component", func() {
		vector, err := componentvector.NewWithOverride(defaultvector.DefaultComponentsYAML)
		Expect(err).NotTo(HaveOccurred())
		for _, newComponent := range registry.ComponentList {
			component, err := newComponent()
			Expect(err).NotTo(HaveOccurred())
			metadata := component.GetComponentMetadata()
			if ref := metadata.ComponentRef; ref != nil {
				version, found := vector.FindComponentVersion(ref.Name)
				Expect(found).To(BeTrue(), "component %s refers to missing vector entry %s", metadata.Name, ref.Name)
				Expect(ref.ValidateVersion(version)).To(Succeed(), "component %s", metadata.Name)
			}
		}
	})

	for _, landscape := range []bool{false, true} {
		name := "base"
		if landscape {
			name = "landscape"
		}
		Context(name, func() {
			var (
				reg            registry.Interface
				fs             afero.Afero
				config         *v1alpha1.LandscapeKitConfiguration
				log            logr.Logger
				logs           strings.Builder
				run            func() error
				valid, invalid *mockComponent
				vector         componentvector.Interface
			)
			BeforeEach(func() {
				fs = afero.Afero{Fs: afero.NewMemMapFs()}
				logs.Reset()
				log = funcr.New(func(_, message string) { logs.WriteString(message) }, funcr.Options{})
				config = &v1alpha1.LandscapeKitConfiguration{
					Repositories: &v1alpha1.RepositoriesConfig{Landscape: &v1alpha1.LandscapeRepositoryConfig{}},
				}
				v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(config)
				var err error
				vector, err = componentvector.NewWithOverride([]byte("components:\n- name: upstream\n  version: v1.4.0\n"))
				Expect(err).NotTo(HaveOccurred())
				reg = newReg(nil, vector, nil)
				valid = &mockComponent{metadata: &components.Metadata{Name: "valid", ComponentRef: &components.ComponentRef{Name: "upstream", MinVersion: "v1.2.3"}}}
				invalid = &mockComponent{metadata: &components.Metadata{Name: "invalid", ComponentRef: &components.ComponentRef{Name: "upstream", MinVersion: "v1.0.0"}}}
				run = func() error {
					opts := &generateoptions.Options{Options: &cmd.Options{Log: log}, Config: config}
					if landscape {
						options, err := components.NewRepositoryLandscapeOptions(opts, fs)
						Expect(err).NotTo(HaveOccurred())
						return reg.GenerateLandscape(options)
					}
					options, err := components.NewRepositoryOptions(opts, fs)
					Expect(err).NotTo(HaveOccurred())
					return reg.GenerateBase(options)
				}
			})

			It("checks every enabled component before generating or updating migration state", func() {
				migrator := &preflightMigrator{}
				reg = newReg(nil, vector, []migration.Registration{{
					ComponentName: "valid",
					Package:       "example.com/valid/migration",
					MinVersion:    "v1.0.0",
					MaxVersion:    "v2.0.0",
					Migrator:      migrator,
				}})
				Expect(reg.RegisterComponent(log, valid)).To(Succeed())
				Expect(reg.RegisterComponent(log, invalid)).To(Succeed())
				state := &migration.State{CompletedMigrations: []migration.StateEntry{{Package: "removed-migration"}}}
				Expect(migration.WriteState(".", fs, state)).To(Succeed())
				Expect(run()).To(MatchError(And(ContainSubstring(`component "invalid"`), ContainSubstring(`componentRef "upstream"`), ContainSubstring("v1.4.0"), ContainSubstring("[1.0.0, 1.3.0)"))))
				Expect(valid.generateBaseCalled || valid.generateLandscapeCalled).To(BeFalse())
				Expect(invalid.generateBaseCalled || invalid.generateLandscapeCalled).To(BeFalse())
				Expect(migrator.called).To(BeFalse())
				actual, err := migration.ReadState(".", fs)
				Expect(err).NotTo(HaveOccurred())
				Expect(actual).To(Equal(state))
			})

			It("aggregates out-of-range and missing references", func() {
				valid.metadata.ComponentRef.Name = "missing"
				Expect(reg.RegisterComponent(log, valid)).To(Succeed())
				Expect(reg.RegisterComponent(log, invalid)).To(Succeed())
				Expect(run()).To(MatchError(And(ContainSubstring(`component "valid"`), ContainSubstring("version is missing"), ContainSubstring(`component "invalid"`), ContainSubstring("outside supported range"))))
			})

			It("warns and proceeds for out-of-range and missing references in Warning mode", func() {
				config.VersionConfig.CheckMode = new(v1alpha1.VersionCheckModeWarning)
				valid.metadata.ComponentRef.Name = "missing"
				Expect(reg.RegisterComponent(log, valid)).To(Succeed())
				Expect(reg.RegisterComponent(log, invalid)).To(Succeed())
				Expect(run()).To(Succeed())
				Expect(valid.generateBaseCalled || valid.generateLandscapeCalled).To(BeTrue())
				Expect(invalid.generateBaseCalled || invalid.generateLandscapeCalled).To(BeTrue())
				Expect(logs.String()).To(And(ContainSubstring("warning"), ContainSubstring("version is missing"), ContainSubstring("outside supported range")))
			})

			It("only checks registered components and skips components without references", func() {
				unversioned := &mockComponent{name: "unversioned"}
				Expect(reg.RegisterComponent(log, valid)).To(Succeed())
				Expect(reg.RegisterComponent(log, unversioned)).To(Succeed())
				Expect(run()).To(Succeed())
				Expect(valid.generateBaseCalled || valid.generateLandscapeCalled).To(BeTrue())
				Expect(unversioned.generateBaseCalled || unversioned.generateLandscapeCalled).To(BeTrue())
				Expect(logs.String()).NotTo(ContainSubstring("warning"))
			})

			It("reports a missing vector instead of panicking", func() {
				reg = newReg(nil, nil, nil)
				Expect(reg.RegisterComponent(log, valid)).To(Succeed())
				Expect(run()).To(MatchError(ContainSubstring("version is missing")))
			})

			It("defaults to Strict when version configuration is absent", func() {
				config.VersionConfig = nil
				Expect(reg.RegisterComponent(log, invalid)).To(Succeed())
				Expect(run()).To(MatchError(ContainSubstring("outside supported range")))
			})
		})
	}
})

type preflightMigrator struct {
	called bool
}

func (m *preflightMigrator) MigrateBase(_ components.Context, _ components.Options) error {
	m.called = true
	return nil
}

func (m *preflightMigrator) MigrateLandscape(_ components.Context, _ components.LandscapeOptions) error {
	m.called = true
	return nil
}
