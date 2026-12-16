# Tests

## Flux Controller Images in E2E Tests

When a PR changes `hack/flux/Dockerfile` or `hack/flux/components-flux-upstream.yaml`, the Prow e2e setup rebuilds all
four Flux controller images and pushes them to the local test registry. Image overrides in the test base repository's
`components.yaml` ensure both the initial deployment and subsequent landscape regeneration use these images.
The setup waits for all four controller deployments to become ready. The existing Kind tests then exercise reconciliation
with the rebuilt controllers on the test host's architecture.

To enable this locally, run `BUILD_FLUX_IMAGES_LOCAL=true make e2e-prepare` after `make kind-up`.
Without this flag or changed Flux build inputs in Prow, the tests use the published images from the component vector.

## OCM Components Test

The package `pkg/ocm/components` includes a set of tests to ensure the proper extraction of image vectors from component descriptors.

These component descriptors are specified according to the [Open Component Model (OCM)](https://ocm.software/) specification and are stored in an OCI repository typically.
The tests validate the correct calculation of imagevector overwrites by comparing the extracted image vectors against expected results.

Imagevector overwrites are relevant in scenarios where the used OCI images and helm charts are not retrieved from the default public OCI repositories.
For example, in air-gapped environments or when using private registries, it is necessary to overwrite the default image references with those from accessible repositories.
If there are adjusted OCM component descriptors available, the image vectors can be extracted from them.

As such adjusted OCM component descriptors are private and cannot be shared publicly, the tests in this package utilize generated mock component descriptors stored locally within the testdata directory.
The generator creates a Kubernetes root OCM descriptor with Kubernetes resources for multiple versions and then uses the public OCI repository at `europe-docker.pkg.dev/gardener-project/releases` to download the OCM descriptors for gardener/gardener and one extension (shoot-cert-service extension).

### Regenerating Test Data

To regenerate these mock component descriptors, you can run `make generate-ocm-testdata` from the root of the repository.
You may want to adjust the configuration file at `pkg/ocm/components/testdata/generator/config.yaml` before running the command to specify different component versions or other parameters.
It should only be necessary if there are new features introduced in the OCM component descriptors or if some new test scenarios may not be covered by the existing test data.
It is expected that the image references checked in the tests of `pkg/ocm/components/components_test.go` have to be updated accordingly after regenerating the test data if the component versions have changed.

## Component Generation Tests

`components.NewRepositoryOptions` and `NewRepositoryLandscapeOptions` return repository-wide settings, not options that can be passed directly to a component.
Direct component tests use `pkg/utils/test.ComponentOptions` or `ComponentLandscapeOptions` to resolve the metadata defaults and supply component-specific options.
