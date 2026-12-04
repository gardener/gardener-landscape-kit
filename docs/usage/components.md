# Component Configuration

Only components listed in `components` are enabled. An omitted or empty list enables no components.

```yaml
components:
- name: flux
- name: gardener-operator
- name: garden
  targetDirectory: components/gardener/garden-local
```

`targetDirectory` overrides the component's complete output directory. It is relative to
`repositories.base.target` for base generation and `repositories.landscape.target` for landscape
generation. In the example above, with targets `content` and `landscapes/local`, Garden manifests
are generated under `content/components/gardener/garden-local` in the base repository and
`landscapes/local/components/gardener/garden-local` in the landscape repository.

An omitted or empty `targetDirectory` preserves the component's default location. This includes
the GitHub component's default `.github` location at the repository root. An explicit GitHub
override is relative to the configured base or landscape target, like other component overrides.
GitHub Actions only discovers workflows in the repository-root `.github/workflows` directory;
relocating them does not change this GitHub requirement.

Generated Flux paths, landscape-to-base references, and component-local `components.yaml` lookup
follow the overridden directory. Components outside `components/` receive an additional Flux
discovery Kustomization when the Flux component is enabled. Generated workload resource names
remain unchanged.

Paths must be relative and cannot contain `..` segments, backslashes, or NUL characters. The
`.glk` directory is reserved. Enabled components cannot have equal or overlapping output
directories, including conflicts with another component's default directory.
When Flux is enabled, Flux and GitHub output must stay outside `components/`, which Flux
recursively reconciles as Kubernetes manifests.

Changing a target directory does **not** migrate existing files, operator edits, or `.glk/defaults`
snapshots. Move these explicitly when migrating an existing landscape; GLK does not delete the
old directory automatically.
