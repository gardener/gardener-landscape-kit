# Component Versions

The Gardener Landscape Kit (GLK) needs to know which versions of Gardener and related components to generate. This document explains how GLK handles component version configuration.

## Component Vector

GLK uses a component vector to determine the versions. A component vector is a YAML file that specifies:
- Component names
- Source repository URLs
- Component versions

### Default Component Vector

GLK includes a default component vector file located at [`componentvector/components.yaml`](../../componentvector/components.yaml). This file is automatically used when no custom vector is configured in the GLK configuration file.

Example of the default component vector structure:

```yaml
components:
- name: github.com/gardener/gardener
  sourceRepository: https://github.com/gardener/gardener
  version: v1.134.1
```

#### Updating Default Component Vector from GLK Release Branch

The included default component vector can be updated from the GLK release branch, where patch updates are regularly applied.
GLK can automatically retrieve the updated `components.yaml` file and use the latest versions from the release branch if a specific configuration flag is set in your GLK configuration.
This allows you to keep your component versions up-to-date with the latest patches provided by the maintainers.

You can enable this feature by adding the following configuration to your `LandscapeKitConfiguration`:

```yaml
apiVersion: landscape.config.gardener.cloud/v1alpha1
kind: LandscapeKitConfiguration
versionConfig:
  defaultVersionsUpdateStrategy: ReleaseBranch
```

### Custom Component Vector

You can pin or override component versions by placing a `components.yaml` file in your base or landscape directory and specifying its location in the config (`componentsFiles`).
The components files are merged in the order they are specified, with later files overriding earlier ones. Landscape files override base files.
This file can also be created (or updated) automatically by running the `resolve plain` command, pointing `--target-dir` at the respective directory:

```bash
gardener-landscape-kit resolve plain \
    --target-dir /path/to/base/dir \
    --config path/to/config-file
```

The file is written to `<target-dir>/components.yaml` and needs to be specified in the config (`componentsFiles`). GLK uses the three-way merge strategy when re-writing it, so any versions you have manually pinned are preserved across subsequent `resolve` runs.

To pin a version, simply edit the file and set the desired version for a component. On the next `generate` run GLK will use the pinned version and show the default version as a comment next to it:

```yaml
components:
- name: github.com/gardener/gardener
  sourceRepository: https://github.com/gardener/gardener
# version: v1.134.1 # <-- gardener-landscape-kit version default
  version: v1.133.0
```

> [!IMPORTANT]
> The landscape-level `components.yaml` (if present) overrides the base-level file, which in turn overrides the built-in defaults.

### Supported Component Versions

Each built-in generator that references a component vector entry declares its supported versions in its embedded `pkg/components/**/meta.yaml`:

```yaml
name: gardener-operator
directory: $COMPONENTS_ROOT/gardener/operator
componentRef:
  name: github.com/gardener/gardener
  minVersion: v1.156.0
  # minorVersionOffset: 3
```

These constraints are maintained with the component's implementation. `minVersion` records the minimum supported baseline and is required whenever `componentRef` is present.

| Field | Meaning |
|---|---|
| `name` | Required name of the related component vector entry. |
| `minVersion` | Required, inclusive lower bound. |
| `maxVersion` | Optional, inclusive upper bound. Must be at least `minVersion`. |
| `minorVersionOffset` | Optional positive integer, default `3`. Used only when `maxVersion` is absent. |

`maxVersion` and `minorVersionOffset` are mutually exclusive. Without an explicit maximum, the exclusive upper bound is `major.(minMinor + offset).0`. For example:

- `minVersion: v1.156.0` allows `>= 1.156.0` and `< 1.159.0`, including all patches of minor versions 156, 157, and 158.
- Adding `minorVersionOffset: 1` allows `>= 1.156.0` and `< 1.157.0`.
- Adding `maxVersion: v1.158.2` allows `>= 1.156.0` and `<= 1.158.2`.
- Setting `minVersion` and `maxVersion` to the same version pins compatibility to that version.

The derived range stays within the same major version. Comparisons use only SemVer's major, minor, and patch numbers for both bounds and the selected version. Pre-release and build metadata are ignored: `v0.10.0-dev` compares as `0.10.0`, while `v1.159.0-rc.1` is rejected by an upper bound of `< 1.159.0`. Non-version values such as `latest` or a bare `sha256:...` digest cannot be range-checked; keep a semantic component `version` and specify artifact digests in resource references.

Both `generate base` and `generate landscape` validate all enabled, registered components against the merged target component vector before generating files or preparing migrations. The previously installed version is not checked against the new generator's supported range. Components without a `componentRef` (such as `github` and `garden-config`) and custom templates discovered through `component-name` files have no declared range to check.

The existing `versionConfig.checkMode` controls compatibility violations as well as the GLK tool-version check:

- **`Strict`** (default): missing, invalid, or out-of-range component versions stop generation. All affected enabled components are reported together, with their references, selected versions, and expected ranges where available.
- **`Warning`**: log compatibility violations and continue generation. Rendering and migration errors can still stop the run.

Invalid constraint declarations in `meta.yaml` fail when the component is loaded, regardless of `checkMode`.

Maintainers should review the declared baseline and range when changing templates or qualifying new component versions. A test checks that every built-in component's range accepts the embedded default vector, so a default version update beyond the range requires an explicit compatibility review and metadata update. The default forward-looking minor window expresses expected compatibility; it does not imply every future version has already been tested.

### Local Component File

Each generated component directory (`components/<component-dir>/`) can contain its own `components.yaml` file.
When present, GLK reads it during `generate` and merges the entries it contains on top of the global component vector — but only for that component's render pass.

This is useful for overriding resource-level data (OCI image repositories, Helm chart tags, etc.) for a single component without touching the global file.

> [!IMPORTANT]
> A local `components.yaml` must not set `version` or `sourceRepository`. Setting either field causes a validation error during `generate`.

Example — patching only the chart OCI image of a component:

```yaml
# components/gardener/garden/components.yaml
components:
- name: github.com/gardener/gardener
  resources:
    chart:
      ociImage:
        repository: my-registry.example.com/charts/gardener
        tag: v1.134.1
```

The `version` and `image` resource values are inherited from the global component vector; only the `chart` resource is overridden here.

### Prefer components.yaml Over Editing Generated Manifests

The `components.yaml` file is the recommended way to control component versions for your landscape.
While GLK's three-way merge preserves user modifications to generated manifests across runs, editing image tags or other version-specific fields directly in generated manifests is not recommended:
the version pins are scattered across many files, not visible in one place, and the manual modifications are not updated automatically even when a new default would have been a meaningful upgrade.

By maintaining versions in `components.yaml`, your version pins survive regeneration and are visible in one place.

### Custom Components

If your landscape includes components that are not part of the GLK default set, add them to `components.yaml` as well:

```yaml
components:
- name: github.com/my-org/my-component
  sourceRepository: https://github.com/my-org/my-component
  version: v1.2.3
```

GLK will read and preserve custom component entries from `components.yaml` during `resolve` and `generate` runs.
This keeps all version information in one place and makes it easy to update or audit.

Alternatively, you can also add custom components to the landscape by creating a separate `components.yaml` file and specifying it in the `componentsFiles` list in your GLK configuration. This allows you to maintain a clear separation between default and custom components.

### Best Effort Maintenance

The component versions in the default vector file ([`componentvector/components.yaml`](../../componentvector/components.yaml)) are maintained on a **best effort basis**. This means:

- Versions are updated periodically by the GLK maintainers
- Updates may not always be immediate or synchronized with upstream releases
- The default vector provides a convenient starting point but may not always reflect the latest versions

### No Automated Qualification

**Important**: There is currently no automated qualification or testing process to verify that the component versions in the default vector work together correctly. This means:

- The default versions are not guaranteed to be compatible with each other
- No automated tests validate version combinations
- Users should test deployments thoroughly in non-production environments first

### Expected Compatibility

Despite the lack of automated qualification, **the maintained versions are expected to work together most of the time**. The GLK maintainers aim to:

- Select component versions that are known to be compatible
- Update versions based on community feedback and issue reports
- Provide reasonable default versions for typical use cases

## Recommendations

For production usage, consider these best practices:

1. **Use Custom Vectors**: Create and maintain your own component vector file with versions that you have tested and validated for your specific use case

2. **Test Before Deploying**: Always test version combinations in development or staging environments before deploying to production

3. **Pin Specific Versions**: Use explicit version tags rather than relying on default versions for critical production landscapes

4. **Track Updates**: Monitor the GLK repository for updates to the default component vector and evaluate whether to adopt new versions
