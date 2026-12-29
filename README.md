# gardener-landscape-kit

[![reuse compliant](https://reuse.software/badge/reuse-compliant.svg)](https://reuse.software/)

> [!WARNING]
> This project is under active development. Breaking changes may occur frequently. Not ready for production use.

## Getting Started

Run the installer without arguments to install the latest GLK release:

```bash
/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/gardener/gardener-landscape-kit/HEAD/install.sh)"
```

To install a specific release, pass its version to the installer:

```bash
GLK_VERSION=v0.9.2
/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/gardener/gardener-landscape-kit/HEAD/install.sh)" -- \
  --version "${GLK_VERSION}"
```

The installer requires `jq` and `yq`. It verifies that the target GitHub release is
immutable, downloads its `component-descriptor.yaml` (defaulting to the latest release,
or the specified release when `--version` is set), verifies the platform binary archive
against its SHA-256 digest, installs it to `~/.glk/bin/`, and prints next steps. Using
the latest installer also ensures that descriptors from older immutable releases are
handled correctly.
By default, the downloaded descriptor is kept in a temporary file and removed when the
installer exits. Pass `--components-file-dir DIR` to keep it at
`DIR/component-descriptor.yaml`; the directory must already exist and an existing
descriptor at that path is replaced.

To use a descriptor downloaded manually, get the asset named
`component-descriptor.yaml` from the desired [GitHub release](https://github.com/gardener/gardener-landscape-kit/releases)
and pass it to the installer:

```bash
/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/gardener/gardener-landscape-kit/HEAD/install.sh)" -- \
  --components-file path/to/component-descriptor.yaml
```

To keep the descriptor downloaded by the installer, pass a directory instead:

```bash
/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/gardener/gardener-landscape-kit/HEAD/install.sh)" -- \
  --components-file-dir path/to/components
```

`gardener-landscape-kit`, short GLK, is a toolkit for generating manifests to facilitate GitOps-based management of Gardener landscapes.

## Scope

This repository provides a set of tools and templates to help you create and manage Gardener landscapes which includes:
- The generation of a GitOps style directory structure
- The generation of base manifests for Gardener and extensions
- The calculation of [Image Vectors](https://github.com/gardener/gardener/blob/3de34e4283ba25895f6012cfaf8b84271942262d/docs/deployment/image_vector.md) from [OCM Component Descriptors](https://ocm.software/docs/getting-started/component-descriptor-example/)
- The support of migration scenarios of checked-in manifests and deployed resources

## Deployment System

All generated manifests are intended to be applied via [Flux](https://fluxcd.io/), a popular GitOps operator for Kubernetes.
Therefore, the toolkit's components produce Kubernetes manifests that Flux automatically applies, based on the corresponding Flux configuration manifests.

## Configuration Overlays

Besides the deployment system, generated manifests must allow configuration overlays for various landscapes.
For this purpose, the toolkit heavily relies on [Kustomize](https://kustomize.io/), a tool to customize Kubernetes configurations.
The resulting repository structure can be realized in various ways. However, the recommended approach is to use one repository per landscape (see [Repo per environment](https://fluxcd.io/flux/guides/repository-structure/#repo-per-environment)).

## Editing Managed Files

GLK preserves user overrides and existing YAML mapping-key order when updating
managed files. See [Editing GLK-managed YAML files](docs/usage/managed-files.md)
for merge and ordering behavior.
