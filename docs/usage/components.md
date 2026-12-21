# Component Configuration

> [!IMPORTANT]
> Changing a target directory does **not** migrate existing files, operator edits, or `.glk/defaults`
> snapshots. Move these explicitly; GLK does not delete the old directory automatically.

Only components listed in `components` are enabled. An omitted or empty list enables no components.

```yaml
components:
- name: flux
- name: gardener-operator
  targetDirectory: custom/operator
- name: garden
```

`targetDirectory` overrides the component's directory **within `components/`**. It is relative to
`<repositories.base.target>/components` for base generation and
`<repositories.landscape.target>/components` for landscape generation. Do not include the
`components/` prefix in the override. With targets `content` and `landscapes/local`, the example generates the operator
under `content/components/custom/operator` in the base repository and `landscapes/local/components/custom/operator`
in the landscape repository. Flux paths and Kustomize base references follow the override;
generated resource names stay unchanged.

An omitted or empty `targetDirectory` preserves the component's default location.
The `flux` and `github` components do not support target directory overrides: Flux stays in
`flux/` under the landscape target, and GitHub stays in `.github/` at the repository root,
where GitHub Actions discovers workflows.

## Component-local overrides

Components that consume chart or image references read a component-local `components.yaml` from
their output directory. For the operator in the example, place landscape overrides in
`landscapes/local/components/custom/operator/components.yaml`:

```yaml
components:
- name: github.com/gardener/gardener
  resources:
    operator:
      helmChart:
        repository: registry.example.org/charts/operator
        tag: v1.100.0
```

This changes the generated operator chart reference during landscape generation. The `garden`
component renders a Garden resource rather than chart or image references, so it does not consume
a component-local vector.

## Flux discovery

When the `flux` component is enabled, `glk-components` reconciles `landscapes/local/components` in this example.
The root `components/kustomization.yaml` references the usual recursive discovery tree.
Default and overridden component directories are discovered in the same way. Workloads are still reconciled
by their own Flux `Kustomization` resources, preserving dependencies and health checks. An empty discovery root
is generated when no workloads are enabled, so Flux can still build it.
Manually placed external components remain automatically discovered under `components/` and
need **no entry in the GLK configuration**. Place a `flux-kustomization.yaml` in each component
directory; GLK references that manifest and leaves the component's workload `Kustomization` and
descendants untouched. Hidden directories are excluded from discovery.

Discovery requires no special load restrictions:

```sh
kustomize build <landscape-target>/components
```

## Path restrictions

Paths must contain non-empty segments using only letters (`a-z`, `A-Z`), digits, dots, underscores, and hyphens.
Hidden (dot-prefixed) segments, `.` and `..` segments, leading or trailing slashes, and repeated slashes are rejected.
The manifest names `kustomization.yaml` and `flux-kustomization.yaml` are reserved and cannot be used as directory segments,
regardless of case.
Overrides always resolve to a subdirectory of `components/`.
Enabled components cannot have equal or overlapping output directories (compared case-insensitively), including conflicts with
another component's default directory.
Repository targets and `baseLink` also reject parent traversal, `.git` and `.glk` segments,
backslashes, and control characters. Generated writes are confined to the repository root;
symlinks in output directories, files, and `.glk/defaults` paths are rejected, including links
to another location inside the repository. This protection is always enabled. Reads through
a symlink-mounted base repository remain supported, but generation cannot write through it.

## Migrating an existing landscape

Discovery is filesystem-based: disabling or moving a component does not exclude its old files.
Remove or move old output explicitly to avoid continued reconciliation or duplicate Flux `Kustomization`
names. Move both the component files and their matching default snapshots before regenerating
if you want to preserve operator edits and three-way merge history.
