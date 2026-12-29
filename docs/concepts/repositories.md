# Repositories

Git repositories are an essential part for landscape and configuration management. In essence, the landscape kit differentiates between two types of repositories:
- **Base Repository**: Contains the core landscape configurations, modules, and shared resources that are common across multiple landscapes.
- **Landscape Repository**: Specific to individual landscapes; typically contains overlay configurations that are merged with the ones found in the base repository.

Also see the Kustomize [base and overlay documentation](https://kubernetes.io/docs/tasks/manage-kubernetes-objects/kustomization/#bases-and-overlays) for more information.

Technically, the Gardener Landscape Kit doesn't use Git directly, but prepares and operates on the directory structure of the local filesystem, that can later be checked in and committed via Git by the user.

## Source Kinds

GLK supports two Flux source kinds for the landscape repository, deduced automatically from which reference field is configured (`gitRepositoryRef` or `ociRepositoryRef`, mutually exclusive):

- **`GitRepository`** (`gitRepositoryRef`): The landscape is sourced from a Git repository. This is the standard approach and supports Flux `GitRepositoryRef` fields (`branch`, `tag`, `semver`, `name`, and `commit`).
- **`OCIRepository`** (`ociRepositoryRef`): The landscape is sourced from an OCI artifact in a container registry and supports Flux `OCIRepositoryRef` fields (`tag`, `digest`, `semver`, and `semverFilter`). This is useful for air-gapped environments, when landscape configurations are distributed as versioned OCI images alongside the software they deploy, or when the base and landscape repositories live in different GitHub instances or organizations, where a Git submodule would require cross-instance read access that may not be available.

## Organization

Whenever Gardener Landscape Kit generates landscape assets, it must have access to both the base repository and the landscape repository. This requirement also applies to the Flux deployment system.
The separation of base and landscape repositories not only allows for a better modularization, but also helps to test changes, like version updates, through different landscape stages (e.g. `development`, `staging`, `production`).

![Base Graduation Diagram](content/base-graduation.png)

To facilitate this, a reference from the landscape repository to the base repository is necessary. This reference can be organized in two ways:

### Monorepo

> [!NOTE]
> A monorepo is not recommended for production usage.

Both the base repository (directories) and landscape repository (directories) are maintained within a single Git repository. The landscape repository contains the base repository as a subdirectory.

### Separate Repositories (Submodule) — Recommended
The base repository and landscape repository are maintained as two distinct Git repositories. The landscape repository includes a reference to the base repository through a [Git submodule](https://git-scm.com/book/en/v2/Git-Tools-Submodules).
In a setup with multiple landscape stages (e.g. `development`, `staging`, `production`), each stage can reference a different commit, branch, or tag of the base repository through its submodule configuration.
This way, changes in the base repository can graduate through the different landscape stages before being applied to production.

Flux natively supports Git submodules via the `recurseSubmodules` field on the [`GitRepository`](https://fluxcd.io/flux/components/source/gitrepositories/) resource, which GLK enables by default in the generated Flux sync configuration.

> [!IMPORTANT]
> Do **not** use the Flux GitRepository [`include`](https://fluxcd.io/flux/components/source/gitrepositories/#include) mechanism to combine base and landscape repositories. The `include` artifact is assembled asynchronously — when Flux reconciles, the included repository may not yet reflect the latest commit. This can cause the landscape to be applied with a stale base, leading to unintended or inconsistent states. Git submodules avoid this problem because Flux fetches the submodule content atomically together with the parent repository.

## Generation

The repository layout must be considered when executing GLK's `generate` command.
Generating the base repository is as simple as providing the path to the base repository directory, e.g.:

```bash
glk generate base -c config-file /path/to/base-repo
```

The generation of the landscape repositories requires the config to describe both the base and landscape repository.
For each repository, every path is interpreted relative to *its own* repository root:

```yaml
apiVersion: landscape.config.gardener.cloud/v1alpha1
kind: LandscapeKitConfiguration
repositories:
  base:
    target: ./
  landscape:
    url: https://github.com/gardener-community/test-landscape  # oci://<registry>/<repo> for OCIRepository
    gitRepositoryRef:  # mutually exclusive with ociRepositoryRef
      branch: main
    # ociRepositoryRef:
    #   tag: v1.0.0
    baseLink: ./base
    target: ./
```

```bash
glk generate landscape -c config-file /path/to/landscape-repo
```

The fields are anchored as follows:
- `repositories.base.target` is the directory inside the **base** repository that holds the generated base content (the output of `glk generate base`). It is used only by `glk generate base`. **Default:** `./` (the base content lives at the repository root).
- `repositories.landscape.url` identifies the landscape repository. For `GitRepository` (`gitRepositoryRef`), the URL is an `http`/`https` or `ssh` Git URL; for `OCIRepository` (`ociRepositoryRef`), it is an OCI registry URL (e.g. `oci://registry.example.com/mycompany/landscape`).
- `repositories.landscape.gitRepositoryRef` and `repositories.landscape.ociRepositoryRef` specify the Flux reference to check out or pull, and are mutually exclusive. The Flux source kind (`GitRepository` or `OCIRepository`) is deduced from which field is configured.
- `repositories.landscape.target` is the directory inside the **landscape** repository that holds the landscape configuration (e.g. `./` when the landscape lives at the repo root, or `./landscapes/first` when multiple landscapes share one repo). **Default:** `./`.
- `repositories.landscape.baseLink` is the path inside the **landscape** repository where the base repository's **root** is mounted (e.g. the Git submodule mount point, or the in-tree subdirectory holding the base repo). The actual base content is located at `path.Join(baseLink, base.target)`. In a [submodule setup](#separate-repositories-submodule--recommended) this is the submodule mount point itself (e.g. `./base`); in a [monorepo setup](#monorepo) it is the root of the in-tree base directory. `base.target` expresses the in-base-repo subpath, so the two fields are joined to reach the content.

In the example above, the landscape repository is checked out at `/path/to/landscape-repo`, the landscape configuration sits at the repository root (`target: ./`), and the base repository is mounted within the landscape repo at `./base` (`baseLink: ./base`) — either as a Git submodule or as an in-tree subdirectory, depending on the chosen [organization](#organization). `base.target: ./` declares that the base content lives at the root of the base repository, so `path.Join(baseLink, base.target) = ./base` — the mount point already *is* the base content directory.
