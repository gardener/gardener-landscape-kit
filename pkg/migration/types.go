// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package migration

import "github.com/gardener/gardener-landscape-kit/pkg/components"

// Interface is implemented by every migration package.
type Interface interface {
	// MigrateBase performs the one-time migration in the context of generate base.
	// Implementations must be idempotent.
	MigrateBase(ctx components.Context, opts components.Options) error
	// MigrateLandscape performs the one-time migration in the context of generate landscape.
	// Implementations must be idempotent.
	MigrateLandscape(ctx components.Context, opts components.LandscapeOptions) error
}

// Registration holds the metadata and migrator instance for a registered migration.
type Registration struct {
	// ComponentName is the name of the component this migration belongs to.
	ComponentName string
	// Package is the fully-qualified Go package path, used as the unique migration ID.
	Package string
	// MinVersion is the minimum component version (inclusive) for which the migration should run.
	MinVersion string
	// MaxVersion is the maximum component version (inclusive) for which the migration should run.
	MaxVersion string
	// Migrator is the migration implementation.
	Migrator Interface
}
