## Start server

```bash
make git-server-up
```

## Runner job image

Startup builds `runner-image/Dockerfile` and pushes it to the local registry. The image includes Node, Docker, Git, and digest-pinned yq. Docker commands use the separate TLS-protected DinD daemon.

To use a published build instead, set `RUNNER_JOB_IMAGE_SOURCE` to a digest-pinned reference before startup:

```bash
export RUNNER_JOB_IMAGE_SOURCE="europe-docker.pkg.dev/gardener-project/snapshots/gardener/gardener-landscape-kit/forgejo-runner-job:ubuntu-latest@sha256:<digest>"
make git-server-up
```

`.github/workflows/build-runner-image.yaml` publishes amd64 and arm64 images on main and supports manual builds. After the first publication, its digest can be set as the default in `dev-setup/env.sh`; Renovate tracks that reference.

Set `RUNNER_JOB_IMAGE_SOURCE=""` to force a local build even when a default image is configured. Prow e2e tests do this automatically when the PR changes the runner image build context.

## Access Web UI

http://git.local.gardener.cloud:6080/gitops

```txt
> User: `gitops`  
> Password: `testtest`
```

## Clone

- Base repo
```bash
git clone http://gitops:testtest@git.local.gardener.cloud:6080/gitops/base.git
```

- Test landscape repo
```bash
git clone http://gitops:testtest@git.local.gardener.cloud:6080/gitops/test-landscape.git
```

## Configure Git Remote in Landscape Repo

`git-sync-secret.yaml`:
```yaml
stringData:
  password: testtest
  username: gitops
```

`gotk-sync.yaml`:
```yaml
  url: http://git.local.gardener.cloud:6080/gitops/test-landscape
```

## Gardener Local Configurations

`helm-release.yaml`:
```yaml
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata:
  name: gardener-operator
  namespace: garden
spec:
  values:
    env:
      - name: GARDENER_OPERATOR_LOCAL
        value: "true"
    hostAliases:
      - hostnames:
          - api.virtual-garden.local.gardener.cloud
        ip: 10.2.10.2
        # config:
        # featureGates:
        # IstioTLSTermination: true
        # VPAInPlaceUpdates: true
```

`kustomization.yaml`:
```yaml
patches:
  - path: helm-release.yaml
```
