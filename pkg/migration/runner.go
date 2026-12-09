// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package migration

import (
	"fmt"

	"github.com/Masterminds/semver/v3"
	"github.com/go-logr/logr"
	"github.com/spf13/afero"
	"k8s.io/apimachinery/pkg/util/sets"

	"github.com/gardener/gardener-landscape-kit/pkg/components"
)

// Runner is the main entry point for running migrations.
// It holds the registered migrations and can prepare a migration state for running per-component migrations.
type Runner struct {
	registrations []Registration
}

// NewRunner creates a new Runner with the given registrations.
func NewRunner(registrations []Registration) (*Runner, error) {
	return &Runner{registrations: registrations}, nil
}

// PreparedRunner holds a loaded migration state and is ready to run per-component migrations.
// Obtain one via Runner.PrepareBase or Runner.PrepareLandscape.
type PreparedRunner struct {
	runner    *Runner
	repoRoot  string
	fs        afero.Afero
	state     *State
	completed map[string]struct{}
}

// Prepare loads the migration state, removes stale entries, and returns a PreparedRunner
// for running base migrations per component. The state file is only written when stale entries
// are removed.
func (r *Runner) Prepare(opts components.Options) (*PreparedRunner, error) {
	return r.prepareState(opts.GetRepoRoot(), opts.GetFilesystem())
}

func (r *Runner) prepareState(repoRoot string, fs afero.Afero) (*PreparedRunner, error) {
	state, err := ReadState(repoRoot, fs)
	if err != nil {
		return nil, fmt.Errorf("failed to read migration state: %w", err)
	}

	registered := r.registeredPackages()
	before := len(state.CompletedMigrations)
	RemoveStaleEntries(state, registered)

	if len(state.CompletedMigrations) != before {
		if err := WriteState(repoRoot, fs, state); err != nil {
			return nil, fmt.Errorf("failed to write migration state after cleanup: %w", err)
		}
	}

	return &PreparedRunner{
		runner:    r,
		repoRoot:  repoRoot,
		fs:        fs,
		state:     state,
		completed: completedSet(state),
	}, nil
}

// RunMigrateBase runs all applicable base migrations for the named component.
func (p *PreparedRunner) RunMigrateBase(componentName string, ctx components.Context, opts components.Options) error {
	for _, reg := range p.runner.registrations {
		if reg.ComponentName != componentName {
			continue
		}
		if err := p.runOne(reg, componentName, ctx, opts.GetLogger(), func() error {
			return reg.Migrator.MigrateBase(ctx, opts)
		}); err != nil {
			return err
		}
	}
	return nil
}

// RunMigrateLandscape runs all applicable landscape migrations for the named component.
func (p *PreparedRunner) RunMigrateLandscape(componentName string, ctx components.Context, opts components.LandscapeOptions) error {
	for _, reg := range p.runner.registrations {
		if reg.ComponentName != componentName {
			continue
		}
		if err := p.runOne(reg, componentName, ctx, opts.GetLogger(), func() error {
			return reg.Migrator.MigrateLandscape(ctx, opts)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (p *PreparedRunner) runOne(reg Registration, componentName string, ctx components.Context, log logr.Logger, migrate func() error) error {
	if _, done := p.completed[reg.Package]; done {
		return nil
	}

	componentCtx, found := ctx.FindComponentContext(componentName)
	if !found {
		// No version context available — treat as first install and skip.
		return nil
	}

	upgradePath := componentCtx.GetUpgradePath()
	if upgradePath.CurrentVersion == "" {
		// First install — no transitional state to fix.
		return nil
	}

	applies, err := inVersionRange(upgradePath.NextVersion, reg.MinVersion, reg.MaxVersion)
	if err != nil {
		return fmt.Errorf("migration %q: invalid version range: %w", reg.Package, err)
	}
	if !applies {
		return nil
	}

	log.Info("Running migration", "package", reg.Package, "component", reg.ComponentName, "version", upgradePath.NextVersion)
	if err := migrate(); err != nil {
		return fmt.Errorf("migration %q failed: %w", reg.Package, err)
	}

	if err := MarkCompleted(p.repoRoot, p.fs, p.state, reg.Package); err != nil {
		return fmt.Errorf("failed to record completed migration %q: %w", reg.Package, err)
	}
	p.completed[reg.Package] = struct{}{}
	return nil
}

func (r *Runner) registeredPackages() sets.Set[string] {
	packages := sets.New[string]()
	for _, reg := range r.registrations {
		packages.Insert(reg.Package)
	}
	return packages
}

func completedSet(state *State) map[string]struct{} {
	m := make(map[string]struct{}, len(state.CompletedMigrations))
	for _, entry := range state.CompletedMigrations {
		m[entry.Package] = struct{}{}
	}
	return m
}

// inVersionRange reports whether version is within [minVersion, maxVersion] (both inclusive).
func inVersionRange(version, minVersion, maxVersion string) (bool, error) {
	v, err := semver.NewVersion(version)
	if err != nil {
		return false, fmt.Errorf("invalid version %q: %w", version, err)
	}

	min, err := semver.NewVersion(minVersion)
	if err != nil {
		return false, fmt.Errorf("invalid minVersion %q: %w", minVersion, err)
	}

	max, err := semver.NewVersion(maxVersion)
	if err != nil {
		return false, fmt.Errorf("invalid maxVersion %q: %w", maxVersion, err)
	}

	return v.GreaterThanEqual(min) && v.LessThanEqual(max), nil
}
