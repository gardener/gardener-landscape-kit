// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package registry_test

import (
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
)

var _ = Describe("Component target directory migrations", func() {
	It("supplies the overridden directory to base and landscape migrations", func() {
		config := &v1alpha1.LandscapeKitConfiguration{
			Components: []v1alpha1.ComponentConfiguration{{Name: "garden", TargetDirectory: "custom/garden"}},
			Repositories: &v1alpha1.RepositoriesConfig{
				Base:      &v1alpha1.BaseRepositoryConfig{Target: "content"},
				Landscape: &v1alpha1.LandscapeRepositoryConfig{Target: "landscape", BaseLink: "base"},
			},
		}
		v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(config)
		fs := afero.Afero{Fs: afero.NewMemMapFs()}
		opts := &generateoptions.Options{Options: &cmd.Options{Log: logr.Discard()}, Config: config, TargetDirPath: "/repo"}
		base, err := components.NewRepositoryOptions(opts, fs)
		Expect(err).NotTo(HaveOccurred())
		landscape, err := components.NewRepositoryLandscapeOptions(opts, fs)
		Expect(err).NotTo(HaveOccurred())
		vector, err := base.GetComponentsVector("")
		Expect(err).NotTo(HaveOccurred())
		migrator := &directoryMigration{}
		reg := newReg(nil, vector, []migration.Registration{{
			ComponentName: "garden", Package: "test/directory", MinVersion: "0.0.0", MaxVersion: "999.0.0", Migrator: migrator,
		}})
		Expect(RegisterAllComponents(logr.Discard(), reg, config)).To(Succeed())
		Expect(reg.GenerateBase(base)).To(Succeed())
		Expect(reg.GenerateLandscape(landscape)).To(Succeed())
		Expect(migrator.base.GetComponentTargetDirectory()).To(Equal("components/custom/garden"))
		Expect(migrator.base.GetComponentRepositoryPath()).To(Equal("content/components/custom/garden"))
		Expect(migrator.landscape.GetComponentRepositoryPath()).To(Equal("landscape/components/custom/garden"))
		Expect(migrator.landscape.GetRelativeBaseComponentPath()).To(Equal("../../../../base/content/components/custom/garden"))
	})
})

type directoryMigration struct {
	base      components.Options
	landscape components.LandscapeOptions
}

func (m *directoryMigration) MigrateBase(_ components.Context, opts components.Options) error {
	m.base = opts
	return nil
}

func (m *directoryMigration) MigrateLandscape(_ components.Context, opts components.LandscapeOptions) error {
	m.landscape = opts
	return nil
}
