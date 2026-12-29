// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package migration_test

import (
	"errors"
	"fmt"
	"path/filepath"

	sourcev1 "github.com/fluxcd/source-controller/api/v1"
	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/afero"

	configv1alpha1 "github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	"github.com/gardener/gardener-landscape-kit/pkg/components"
	. "github.com/gardener/gardener-landscape-kit/pkg/migration"
	utilscomponentvector "github.com/gardener/gardener-landscape-kit/pkg/utils/componentvector"
)

// fakeComponentContext implements components.ComponentContext for tests.
type fakeComponentContext struct {
	currentVersion string
	nextVersion    string
}

func (f *fakeComponentContext) GetUpgradePath() components.UpgradePath {
	return components.UpgradePath{CurrentVersion: f.currentVersion, NextVersion: f.nextVersion}
}

// fakeContext implements components.Context for tests.
type fakeContext struct {
	contexts map[string]components.ComponentContext
}

func (f *fakeContext) Own(m components.MetadataInterface) (components.ComponentContext, error) {
	ctx, ok := f.contexts[m.GetComponentMetadata().Name]
	if !ok {
		return nil, fmt.Errorf("component %q not found", m.GetComponentMetadata().Name)
	}
	return ctx, nil
}

func (f *fakeContext) FindComponentContext(name string) (components.ComponentContext, bool) {
	ctx, ok := f.contexts[name]
	return ctx, ok
}

// fakeOptions implements components.Options for tests.
type fakeOptions struct {
	fs         afero.Afero
	targetPath string
	logger     logr.Logger
}

func (o *fakeOptions) GetComponentsVector(_ string) (utilscomponentvector.Interface, error) {
	return nil, nil
}
func (o *fakeOptions) GetRepoRoot() string                    { return filepath.Dir(o.targetPath) }
func (o *fakeOptions) GetTargetPath() string                  { return o.targetPath }
func (o *fakeOptions) GetFilesystem() afero.Afero             { return o.fs }
func (o *fakeOptions) GetLogger() logr.Logger                 { return o.logger }
func (o *fakeOptions) GetMergeMode() configv1alpha1.MergeMode { return "" }
func (o *fakeOptions) GetVersionCheckMode() configv1alpha1.VersionCheckMode {
	return configv1alpha1.VersionCheckModeStrict
}
func (o *fakeOptions) GetComponentTargetDirectory() string { return "" }
func (o *fakeOptions) GetComponentRepositoryPath() string  { return "" }

// fakeLandscapeOptions wraps fakeOptions and also implements components.LandscapeOptions.
type fakeLandscapeOptions struct {
	fakeOptions
}

func (o *fakeLandscapeOptions) GetLandscapeURL() string { return "" }
func (o *fakeLandscapeOptions) GetGitRepositoryRef() *sourcev1.GitRepositoryRef {
	return nil
}
func (o *fakeLandscapeOptions) GetOCIRepositoryRef() *sourcev1.OCIRepositoryRef {
	return nil
}
func (o *fakeLandscapeOptions) GetRelativeBasePath() string          { return "" }
func (o *fakeLandscapeOptions) GetBaseLink() string                  { return "" }
func (o *fakeLandscapeOptions) GetRelativeLandscapePath() string     { return "" }
func (o *fakeLandscapeOptions) GetRelativeBaseComponentPath() string { return "" }
func (o *fakeLandscapeOptions) GetSourceKind() string                { return "" }

// newFakeContext wraps a single component context under the given name.
func newFakeContext(name string, compCtx components.ComponentContext) *fakeContext {
	return &fakeContext{contexts: map[string]components.ComponentContext{name: compCtx}}
}

// fakeMigrator records whether MigrateBase/MigrateLandscape was called.
type fakeMigrator struct {
	baseCalled      bool
	landscapeCalled bool
	baseErr         error
	landscapeErr    error
}

func (m *fakeMigrator) MigrateBase(_ components.Context, _ components.Options) error {
	m.baseCalled = true
	return m.baseErr
}

func (m *fakeMigrator) MigrateLandscape(_ components.Context, _ components.LandscapeOptions) error {
	m.landscapeCalled = true
	return m.landscapeErr
}

// mustNewRunner calls NewRunner and panics on error.
func mustNewRunner(regs []Registration) *Runner {
	r, err := NewRunner(regs)
	Expect(err).NotTo(HaveOccurred())
	return r
}

var _ = Describe("Runner", func() {
	var (
		fs         afero.Afero
		targetPath string
		opts       components.Options
		lopts      components.LandscapeOptions
	)

	BeforeEach(func() {
		fs = afero.Afero{Fs: afero.NewMemMapFs()}
		targetPath = "/repo/base"
		opts = &fakeOptions{fs: fs, targetPath: targetPath, logger: logr.Discard()}
		lopts = &fakeLandscapeOptions{fakeOptions{fs: fs, targetPath: targetPath, logger: logr.Discard()}}
	})

	Describe("#Prepare / #RunComponentBase", func() {
		It("should run a migration when version is in range", func() {
			migrator := &fakeMigrator{}
			componentCtx := &fakeComponentContext{currentVersion: "1.0.0", nextVersion: "1.5.0"}
			ctx := newFakeContext("mycomp", componentCtx)

			runner := mustNewRunner([]Registration{{
				ComponentName: "mycomp",
				Package:       "example.com/migrations/m1",
				MinVersion:    "1.0.0",
				MaxVersion:    "2.0.0",
				Migrator:      migrator,
			}})

			prepared, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())
			Expect(prepared.RunMigrateBase("mycomp", ctx, opts)).To(Succeed())
			Expect(migrator.baseCalled).To(BeTrue())

			state, err := ReadState(targetPath, fs)
			Expect(err).NotTo(HaveOccurred())
			Expect(state.CompletedMigrations).To(HaveLen(1))
			Expect(state.CompletedMigrations[0].Package).To(Equal("example.com/migrations/m1"))
		})

		It("should accept v-prefixed version strings (semver with leading v)", func() {
			migrator := &fakeMigrator{}
			componentCtx := &fakeComponentContext{currentVersion: "v1.0.0", nextVersion: "v1.5.0"}
			ctx := newFakeContext("mycomp", componentCtx)

			runner := mustNewRunner([]Registration{{
				ComponentName: "mycomp",
				Package:       "example.com/migrations/m1",
				MinVersion:    "v1.0.0",
				MaxVersion:    "v2.0.0",
				Migrator:      migrator,
			}})

			prepared, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())
			Expect(prepared.RunMigrateBase("mycomp", ctx, opts)).To(Succeed())
			Expect(migrator.baseCalled).To(BeTrue())
		})

		It("should return an error for an invalid version string", func() {
			migrator := &fakeMigrator{}
			componentCtx := &fakeComponentContext{currentVersion: "1.0.0", nextVersion: "not-a-version"}
			ctx := newFakeContext("mycomp", componentCtx)

			runner := mustNewRunner([]Registration{{
				ComponentName: "mycomp",
				Package:       "example.com/migrations/m1",
				MinVersion:    "1.0.0",
				MaxVersion:    "2.0.0",
				Migrator:      migrator,
			}})

			prepared, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())
			err = prepared.RunMigrateBase("mycomp", ctx, opts)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("invalid version range"))
		})

		It("should run a migration on first install (CurrentVersion empty)", func() {
			migrator := &fakeMigrator{}
			componentCtx := &fakeComponentContext{currentVersion: "", nextVersion: "1.5.0"}
			ctx := newFakeContext("mycomp", componentCtx)

			runner := mustNewRunner([]Registration{{
				ComponentName: "mycomp",
				Package:       "example.com/migrations/m1",
				MinVersion:    "1.0.0",
				MaxVersion:    "2.0.0",
				Migrator:      migrator,
			}})

			prepared, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())
			Expect(prepared.RunMigrateBase("mycomp", ctx, opts)).To(Succeed())
			Expect(migrator.baseCalled).To(BeTrue())
		})

		It("should store the migration state in the target path instead of the repository root", func() {
			migrator := &fakeMigrator{}
			ctx := newFakeContext("mycomp", &fakeComponentContext{currentVersion: "1.0.0", nextVersion: "1.5.0"})

			runner := mustNewRunner([]Registration{{
				ComponentName: "mycomp",
				Package:       "example.com/migrations/m1",
				MinVersion:    "1.0.0",
				MaxVersion:    "2.0.0",
				Migrator:      migrator,
			}})

			prepared, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())
			Expect(prepared.RunMigrateBase("mycomp", ctx, opts)).To(Succeed())

			stateFile := filepath.Join(opts.GetTargetPath(), ".glk", "meta", StateFileName)
			Expect(fs.Exists(stateFile)).To(BeTrue())
			Expect(fs.Exists(filepath.Join(opts.GetRepoRoot(), ".glk", "meta", StateFileName))).To(BeFalse())
		})

		It("should not run a migration when NextVersion is below MinVersion", func() {
			migrator := &fakeMigrator{}
			componentCtx := &fakeComponentContext{currentVersion: "0.9.0", nextVersion: "0.9.5"}
			ctx := newFakeContext("mycomp", componentCtx)

			runner := mustNewRunner([]Registration{{
				ComponentName: "mycomp",
				Package:       "example.com/migrations/m1",
				MinVersion:    "1.0.0",
				MaxVersion:    "2.0.0",
				Migrator:      migrator,
			}})

			prepared, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())
			Expect(prepared.RunMigrateBase("mycomp", ctx, opts)).To(Succeed())
			Expect(migrator.baseCalled).To(BeFalse())
		})

		It("should not run a migration when NextVersion is above MaxVersion", func() {
			migrator := &fakeMigrator{}
			componentCtx := &fakeComponentContext{currentVersion: "2.0.0", nextVersion: "2.1.0"}
			ctx := newFakeContext("mycomp", componentCtx)

			runner := mustNewRunner([]Registration{{
				ComponentName: "mycomp",
				Package:       "example.com/migrations/m1",
				MinVersion:    "1.0.0",
				MaxVersion:    "2.0.0",
				Migrator:      migrator,
			}})

			prepared, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())
			Expect(prepared.RunMigrateBase("mycomp", ctx, opts)).To(Succeed())
			Expect(migrator.baseCalled).To(BeFalse())
		})

		It("should run on the inclusive MinVersion boundary", func() {
			migrator := &fakeMigrator{}
			componentCtx := &fakeComponentContext{currentVersion: "0.9.0", nextVersion: "1.0.0"}
			ctx := newFakeContext("mycomp", componentCtx)

			runner := mustNewRunner([]Registration{{
				ComponentName: "mycomp",
				Package:       "example.com/migrations/m1",
				MinVersion:    "1.0.0",
				MaxVersion:    "2.0.0",
				Migrator:      migrator,
			}})

			prepared, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())
			Expect(prepared.RunMigrateBase("mycomp", ctx, opts)).To(Succeed())
			Expect(migrator.baseCalled).To(BeTrue())
		})

		It("should run on the inclusive MaxVersion boundary", func() {
			migrator := &fakeMigrator{}
			componentCtx := &fakeComponentContext{currentVersion: "1.9.0", nextVersion: "2.0.0"}
			ctx := newFakeContext("mycomp", componentCtx)

			runner := mustNewRunner([]Registration{{
				ComponentName: "mycomp",
				Package:       "example.com/migrations/m1",
				MinVersion:    "1.0.0",
				MaxVersion:    "2.0.0",
				Migrator:      migrator,
			}})

			prepared, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())
			Expect(prepared.RunMigrateBase("mycomp", ctx, opts)).To(Succeed())
			Expect(migrator.baseCalled).To(BeTrue())
		})

		It("should skip a migration that has already been completed", func() {
			migrator := &fakeMigrator{}
			componentCtx := &fakeComponentContext{currentVersion: "1.0.0", nextVersion: "1.5.0"}
			ctx := newFakeContext("mycomp", componentCtx)

			state := &State{CompletedMigrations: []StateEntry{{Package: "example.com/migrations/m1"}}}
			Expect(WriteState(targetPath, fs, state)).To(Succeed())

			runner := mustNewRunner([]Registration{{
				ComponentName: "mycomp",
				Package:       "example.com/migrations/m1",
				MinVersion:    "1.0.0",
				MaxVersion:    "2.0.0",
				Migrator:      migrator,
			}})

			prepared, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())
			Expect(prepared.RunMigrateBase("mycomp", ctx, opts)).To(Succeed())
			Expect(migrator.baseCalled).To(BeFalse())
		})

		It("should stop and return an error when a migration fails", func() {
			m1 := &fakeMigrator{baseErr: errors.New("disk full")}
			m2 := &fakeMigrator{}
			componentCtx := &fakeComponentContext{currentVersion: "1.0.0", nextVersion: "1.5.0"}
			ctx := newFakeContext("mycomp", componentCtx)

			runner := mustNewRunner([]Registration{
				{ComponentName: "mycomp", Package: "example.com/migrations/m1", MinVersion: "1.0.0", MaxVersion: "2.0.0", Migrator: m1},
				{ComponentName: "mycomp", Package: "example.com/migrations/m2", MinVersion: "1.0.0", MaxVersion: "2.0.0", Migrator: m2},
			})

			prepared, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())
			err = prepared.RunMigrateBase("mycomp", ctx, opts)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("disk full"))
			Expect(m2.baseCalled).To(BeFalse())

			// Failed migration must NOT be recorded as completed.
			state, readErr := ReadState(targetPath, fs)
			Expect(readErr).NotTo(HaveOccurred())
			packages := make([]string, len(state.CompletedMigrations))
			for i, e := range state.CompletedMigrations {
				packages[i] = e.Package
			}
			Expect(packages).NotTo(ContainElement("example.com/migrations/m1"))
		})

		It("should clean up stale entries before running", func() {
			componentCtx := &fakeComponentContext{currentVersion: "1.0.0", nextVersion: "1.5.0"}
			ctx := newFakeContext("mycomp", componentCtx)

			state := &State{CompletedMigrations: []StateEntry{{Package: "example.com/migrations/dropped"}}}
			Expect(WriteState(targetPath, fs, state)).To(Succeed())

			runner := mustNewRunner([]Registration{{
				ComponentName: "mycomp",
				Package:       "example.com/migrations/active",
				MinVersion:    "1.0.0",
				MaxVersion:    "2.0.0",
				Migrator:      &fakeMigrator{},
			}})

			prepared, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())
			Expect(prepared.RunMigrateBase("mycomp", ctx, opts)).To(Succeed())

			read, err := ReadState(targetPath, fs)
			Expect(err).NotTo(HaveOccurred())
			for _, e := range read.CompletedMigrations {
				Expect(e.Package).NotTo(Equal("example.com/migrations/dropped"))
			}
		})

		It("should not write the state file when no stale entries were removed and no migrations ran", func() {
			runner := mustNewRunner([]Registration{{
				ComponentName: "mycomp",
				Package:       "example.com/migrations/m1",
				MinVersion:    "1.0.0",
				MaxVersion:    "2.0.0",
				Migrator:      &fakeMigrator{},
			}})

			_, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())

			// No migrations ran (no componentCtx was provided), so no state file should have been written.
			exists, err := fs.Exists("/repo/.glk/meta/" + StateFileName)
			Expect(err).NotTo(HaveOccurred())
			Expect(exists).To(BeFalse())
		})

		It("should skip migrations for a different component name", func() {
			migrator := &fakeMigrator{}
			componentCtx := &fakeComponentContext{currentVersion: "1.0.0", nextVersion: "1.5.0"}
			ctx := newFakeContext("mycomp", componentCtx)

			runner := mustNewRunner([]Registration{{
				ComponentName: "other-component",
				Package:       "example.com/migrations/m1",
				MinVersion:    "1.0.0",
				MaxVersion:    "2.0.0",
				Migrator:      migrator,
			}})

			prepared, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())
			Expect(prepared.RunMigrateBase("mycomp", ctx, opts)).To(Succeed())
			Expect(migrator.baseCalled).To(BeFalse())
		})

		It("should run migrations for each component independently via shared PreparedRunner", func() {
			m1 := &fakeMigrator{}
			m2 := &fakeMigrator{}
			ctx1 := newFakeContext("comp1", &fakeComponentContext{currentVersion: "1.0.0", nextVersion: "1.5.0"})
			ctx2 := newFakeContext("comp2", &fakeComponentContext{currentVersion: "1.0.0", nextVersion: "1.5.0"})

			runner := mustNewRunner([]Registration{
				{ComponentName: "comp1", Package: "example.com/migrations/m1", MinVersion: "1.0.0", MaxVersion: "2.0.0", Migrator: m1},
				{ComponentName: "comp2", Package: "example.com/migrations/m2", MinVersion: "1.0.0", MaxVersion: "2.0.0", Migrator: m2},
			})

			prepared, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())
			Expect(prepared.RunMigrateBase("comp1", ctx1, opts)).To(Succeed())
			Expect(prepared.RunMigrateBase("comp2", ctx2, opts)).To(Succeed())
			Expect(m1.baseCalled).To(BeTrue())
			Expect(m2.baseCalled).To(BeTrue())

			state, err := ReadState(targetPath, fs)
			Expect(err).NotTo(HaveOccurred())
			Expect(state.CompletedMigrations).To(HaveLen(2))
		})
	})

	Describe("#Prepare / #RunComponentLandscape", func() {
		It("should run a landscape migration when version is in range", func() {
			migrator := &fakeMigrator{}
			componentCtx := &fakeComponentContext{currentVersion: "1.0.0", nextVersion: "1.5.0"}
			ctx := newFakeContext("mycomp", componentCtx)

			runner := mustNewRunner([]Registration{{
				ComponentName: "mycomp",
				Package:       "example.com/migrations/m1",
				MinVersion:    "1.0.0",
				MaxVersion:    "2.0.0",
				Migrator:      migrator,
			}})

			prepared, err := runner.Prepare(lopts)
			Expect(err).NotTo(HaveOccurred())
			Expect(prepared.RunMigrateLandscape("mycomp", ctx, lopts)).To(Succeed())
			Expect(migrator.landscapeCalled).To(BeTrue())

			state, err := ReadState(targetPath, fs)
			Expect(err).NotTo(HaveOccurred())
			Expect(state.CompletedMigrations).To(HaveLen(1))
			Expect(state.CompletedMigrations[0].Package).To(Equal("example.com/migrations/m1"))
		})

		It("should not invoke MigrateBase when running in the landscape context", func() {
			migrator := &fakeMigrator{}
			componentCtx := &fakeComponentContext{currentVersion: "1.0.0", nextVersion: "1.5.0"}
			ctx := newFakeContext("mycomp", componentCtx)

			runner := mustNewRunner([]Registration{{
				ComponentName: "mycomp",
				Package:       "example.com/migrations/m1",
				MinVersion:    "1.0.0",
				MaxVersion:    "2.0.0",
				Migrator:      migrator,
			}})

			prepared, err := runner.Prepare(lopts)
			Expect(err).NotTo(HaveOccurred())
			Expect(prepared.RunMigrateLandscape("mycomp", ctx, lopts)).To(Succeed())
			Expect(migrator.baseCalled).To(BeFalse())
		})
	})

	Describe("dual-interface migration", func() {
		It("should run via whichever phase executes first and skip the other", func() {
			dual := &fakeMigrator{}
			componentCtx := &fakeComponentContext{currentVersion: "1.0.0", nextVersion: "1.5.0"}
			ctx := newFakeContext("mycomp", componentCtx)

			runner := mustNewRunner([]Registration{{
				ComponentName: "mycomp",
				Package:       "example.com/migrations/m1",
				MinVersion:    "1.0.0",
				MaxVersion:    "2.0.0",
				Migrator:      dual,
			}})

			// Run base first — marks the package done.
			preparedBase, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())
			Expect(preparedBase.RunMigrateBase("mycomp", ctx, opts)).To(Succeed())
			Expect(dual.baseCalled).To(BeTrue())

			// Landscape phase must be skipped because the package is already completed.
			preparedLandscape, err := runner.Prepare(lopts)
			Expect(err).NotTo(HaveOccurred())
			Expect(preparedLandscape.RunMigrateLandscape("mycomp", ctx, lopts)).To(Succeed())
			Expect(dual.landscapeCalled).To(BeFalse())

			// Only one state entry.
			state, err := ReadState(targetPath, fs)
			Expect(err).NotTo(HaveOccurred())
			Expect(state.CompletedMigrations).To(HaveLen(1))
		})

		It("should not re-run the landscape phase if the migration was already completed in base", func() {
			dual := &fakeMigrator{}
			componentCtx := &fakeComponentContext{currentVersion: "1.0.0", nextVersion: "1.5.0"}
			ctx := newFakeContext("mycomp", componentCtx)

			runner := mustNewRunner([]Registration{{
				ComponentName: "mycomp",
				Package:       "example.com/migrations/m1",
				MinVersion:    "1.0.0",
				MaxVersion:    "2.0.0",
				Migrator:      dual,
			}})

			// Run base first — marks the package as completed.
			preparedBase, err := runner.Prepare(opts)
			Expect(err).NotTo(HaveOccurred())
			Expect(preparedBase.RunMigrateBase("mycomp", ctx, opts)).To(Succeed())
			Expect(dual.baseCalled).To(BeTrue())

			// Run landscape — package is already done, must be skipped.
			preparedLandscape, err := runner.Prepare(lopts)
			Expect(err).NotTo(HaveOccurred())
			Expect(preparedLandscape.RunMigrateLandscape("mycomp", ctx, lopts)).To(Succeed())
			Expect(dual.landscapeCalled).To(BeFalse())

			// Only one state entry.
			state, err := ReadState(targetPath, fs)
			Expect(err).NotTo(HaveOccurred())
			Expect(state.CompletedMigrations).To(HaveLen(1))
		})
	})
})
