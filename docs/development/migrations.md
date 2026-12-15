# Component Migrations

This document describes how to write, register, and test component migrations in GLK.

## Overview

A **migration** is a one-time operation that runs after manifest generation and handles transitional state between component versions — for example, rewriting a field that moved to a new location, or deleting a resource that was replaced. Migrations are idempotent Go packages registered in a component's `meta.yaml`.

The migration runner runs each component's migrations immediately after that component's `GenerateBase`/`GenerateLandscape` call. Each migration runs at most once per installation per generation context (base or landscape), tracked by a state file in `.glk/meta/migration-state.yaml`.

## When to Write a Migration

Write a migration when upgrading a component requires a one-time change to already-generated manifests that the normal three-way merge cannot handle automatically. Examples:

- A field was renamed or moved to a different manifest.
- A resource was removed and its replacement has a different name (the old one must be deleted).
- An annotation or label format changed and old values are invalid.

Do **not** write a migration for changes that the three-way merge handles naturally (e.g. a new field with a new default value).

## Interface

A migration package implements `migration.Interface`:

```go
type Interface interface {
    MigrateBase(ctx components.Context, opts components.Options) error
    MigrateLandscape(ctx components.Context, opts components.LandscapeOptions) error
}
```

The interface is defined in `pkg/migration/types.go`. Both methods must be implemented; return `nil` from either if no work is needed in that generation context.

The `ctx` parameter is the same `components.Context` that `GenerateBase`/`GenerateLandscape` receive — the full component registry for the current run. Use it to access other component contexts when a migration spans multiple components. For the common case of inspecting the current component's upgrade path, call `ctx.FindComponentContext(componentName)`:

```go
compCtx, found := ctx.FindComponentContext("garden")
if found {
    path := compCtx.GetUpgradePath()
    // path.CurrentVersion — version currently deployed (value taken from component.yaml state file)
    // path.NextVersion    — version being deployed
}
```

The `opts` parameter provides filesystem access, the target path, logger, and the component vector — the same set of capabilities available to `GenerateBase`/`GenerateLandscape`.

## Writing a Migration

### 1. Create the migration package

Create a new package under the component's directory:

```
pkg/components/gardener/garden/migrations/
└── my-migration/
    └── migration.go
```

The package must export an implementation of `migration.Interface`:

```go
package mymigration

import (
    "github.com/gardener/gardener-landscape-kit/pkg/components"
)

// Migration implements migration.Interface.
type Migration struct{}

func (m *Migration) MigrateBase(ctx components.Context, opts components.Options) error {
    log := opts.GetLogger()
    fs := opts.GetFilesystem()
    targetPath := opts.GetTargetPath()

    // Perform the migration using fs and targetPath.
    // The operation must be idempotent: it must produce the correct result whether applied once or multiple times.
    // Although the runner guarantees at-most-once execution under normal conditions, idempotency
    // is required as a defensive measure — e.g. if the state file is lost or manually reset.
    log.Info("running my-migration (base)")
    _ = fs
    _ = targetPath
    return nil
}

func (m *Migration) MigrateLandscape(ctx components.Context, opts components.LandscapeOptions) error {
    // Return nil if no landscape-specific work is needed.
    return nil
}
```

### 2. Register the migration in `meta.yaml`

Add a `migrations` entry to the component's `meta.yaml`:

```yaml
name: garden
directory: $COMPONENTS_ROOT/gardener/garden
componentRef:
  name: github.com/gardener/gardener
  minVersion: v1.100.0
  maxVersion: v1.110.0

migrations:
  - minVersion: 1.100.0
    maxVersion: 1.110.0
    package: github.com/gardener/gardener-landscape-kit/pkg/components/gardener/garden/migrations/my-migration
```

| Field | Description |
|---|---|
| `minVersion` | First component version (inclusive) for which this migration should run. |
| `maxVersion` | Last component version (inclusive) for which this migration should run. |
| `package` | Fully-qualified Go package path. Must export a `Migration` type satisfying at least one migration interface. Used as the unique migration ID. |

The `componentRef` declares the generator's [supported component versions](../usage/versions.md#supported-component-versions).
Its bounds are separate from each migration's bounds. Generation validates the supported range before any component or migration runs.

The version check is applied against `NextVersion` (the version being deployed). Migrations also run on the initial generation of a component (`CurrentVersion == ""`), because the generation is idempotent and the state produced by it may itself need to be migrated.

### 3. Run code generation

After adding or modifying a migration registration, run:

```bash
make generate
```

This walks all `meta.yaml` files and regenerates `pkg/registry/zz_generated_migrations.go`, which wires every registered migration package into the runner.
Afterwards, it also updates the dependencies of the `gardener-landscape-kit` binary in `dev-setup/skaffold.yaml`, so the changes to this file (e.g. for a new or renamed migration package) need to be committed as well.

## Migration State

The runner tracks completed migrations in `.glk/meta/migration-state.yaml` inside the target directory of the generated repository (`base.target` for the base, `landscape.target` for the landscape), so base and landscape each keep their own state, even in a monorepo.
The file is committed to the GitOps repository alongside the generated manifests. 

Example:
```yaml
completedMigrations:
- package: github.com/gardener/gardener-landscape-kit/pkg/components/gardener/garden/migrations/my-migration
  completedAt: "2026-11-01T10:00:00Z"
```

A migration runs only once, keyed by its package path. When a migration package is removed from `meta.yaml` (dropped from GLK), its entry is automatically cleaned up from the state file on the next run.

## Execution Order

For each registered component, the runner executes all of that component's applicable migrations in the order they are listed in `meta.yaml`, immediately after that component's generation function is called. This means migrations and generation are interleaved by component:

```
for each component (in registration order):
    call component.GenerateBase / component.GenerateLandscape
    run component migrations (base or landscape context)
```

The full CLI flow for `generate base` is:

```
RegisterAllComponents → GenerateBase (interleaves per-component migrations and generation)
```

And for `generate landscape`:

```
RegisterAllComponents → GenerateLandscape (interleaves per-component migrations and generation)
```

## Error Handling

If a migration returns an error, the runner stops immediately and generation does not proceed. The failed migration is **not** marked as completed in the state file, so it will be retried on the next run.

Because a migration may be retried after a partial failure, implementations **must be idempotent** — applying the same migration twice must produce the same result as applying it once. For example, check whether a file or field already exists before writing it, and treat a missing resource as a no-op rather than an error.

## Testing

Write unit tests in a `_test.go` file inside the migration package. Use the standard `afero.MemMapFs` for filesystem operations. The `pkg/utils/test` package provides two helpers:

- `test.NewOptions(fs, repoRoot)` — returns a `components.Options` backed by the given in-memory filesystem.
- `test.NewComponentContext(currentVersion, nextVersion)` — returns a `components.ComponentContext` with the given upgrade path, for use with `utilstest.NewContext` or directly when constructing a fake registry.

```go
package mymigration_test

import (
    "testing"

    "github.com/spf13/afero"
    mymigration "github.com/gardener/gardener-landscape-kit/pkg/components/gardener/garden/migrations/my-migration"
    utilstest "github.com/gardener/gardener-landscape-kit/pkg/utils/test"
)

func TestMigrateBase(t *testing.T) {
    fs := afero.NewMemMapFs()
    opts := utilstest.NewOptions(fs, "/repo")
    ctx := utilstest.NewContext("garden", "1.105.0", "1.106.0")

    m := &mymigration.Migration{}
    if err := m.MigrateBase(ctx, opts); err != nil {
        t.Fatal(err)
    }

    // Assert expected filesystem state.
}
```

## Example

A complete no-op reference migration is provided at:

```
pkg/components/gardener/garden/migrations/example/
```

It demonstrates the standard package layout and how to implement `migration.Interface`. It is intentionally not registered in any `meta.yaml` — copy it as a starting point for real migrations and register your copy.
