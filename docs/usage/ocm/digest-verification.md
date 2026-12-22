# Digest Verification

## Background

OCM component descriptors are fetched from OCI registries by tag, and tags are mutable.
Without further checks, `glk resolve ocm` trusts whatever descriptor the registry returns.
A swapped descriptor, or an outdated version slipped in, would end up in `components.yaml` unnoticed.

Digest verification moves the trust anchor from the registry tags into your GLK configuration.
A digest is a hash over the *normalised* component descriptor (see [OCM normalisation](https://ocm.software/docs/)).
Normalisation leaves out data that is not part of the signature, such as non-signing labels, so that the digest stays stable.

## How it works

`resolve ocm` performs these checks while walking the descriptor tree:

1. **Identity check:** every fetched descriptor must carry the name and version that was requested.
   A registry cannot serve a descriptor under another component's identity.
2. **Root digest:** if `ocm.rootComponent.digest` is configured, the root descriptor is verified against it.
   If it is not configured, the actual digest is logged (`Root component digest is not pinned`) so it can be copied into the configuration.
3. **Reference digests:** each `componentReferences[]` entry may carry a digest of the referenced component.
   After the walk, GLK recomputes the digest of each child and compares it with the digest expected by its parents.
   The check runs after the walk because several parents can share a child and are processed concurrently.
   On a mismatch, resolution fails and `components.yaml` is not written.
4. **Coverage statistics:** GLK logs how many resolved components and references carry a digest (`Component reference digest statistics`), also if verification fails.
5. **Unique versions:** a component must resolve to exactly one version.
   Otherwise resolution fails and lists the versions and the components referencing them.
   Before, the last entry won, so an authentic but outdated version could replace the intended one.

References without a digest, or with the hash algorithm `NO-DIGEST` or the normalisation algorithm `EXCLUDE-FROM-SIGNATURE`, are not verified.

## Configuration

Pin the root component by digest:

```yaml
apiVersion: landscape.config.gardener.cloud/v1alpha1
kind: LandscapeKitConfiguration
ocm:
  rootComponent:
    name: my.private-github.com/gardener/my-root-component
    version: 0.123.0
    digest:
      hashAlgorithm: SHA-256
      normalisationAlgorithm: jsonNormalisation/v4alpha3
      value: <hex-digest>
```

Supported values:

| Field                    | Values                                                                                                                                              |
|--------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------|
| `hashAlgorithm`          | `SHA-256`, `SHA-512`                                                                                                                                |
| `normalisationAlgorithm` | `jsonNormalisation/v4alpha3` (recommended), `jsonNormalisation/v4alpha2`, `jsonNormalisation/v4alpha1`, `jsonNormalisation/v3`, `jsonNormalisation/v1` |
| `value`                  | hex encoded digest                                                                                                                                  |

To obtain the digest, run `resolve ocm` once without it and copy the value from the log line `Root component digest is not pinned`.
Only do this for a descriptor you have verified by other means, for example from a trusted release pipeline.

The flag `--require-digests` makes the verification mandatory:

```bash
glk resolve ocm -c landscapekitconfiguration.yaml --target-dir /path/to/landscape-or-base-repo --require-digests
```

With the flag, resolution fails unless

- the root digest is configured, and
- every other component is referenced with a digest by at least one parent.

## Prerequisites

- The root digest must be maintained in the GLK configuration together with the root version. Updating the version means updating the digest.
- Reference digests only help if the publisher of the descriptors fills them in (`componentReferences[].digest`). **Current Gardener descriptors leave reference digests empty**, so the reference check does nothing for them until publishers set them. The coverage statistics make this visible.
- The digest is computed with an OCM normalisation algorithm GLK can verify (see above). Digests created with other algorithms cannot be used.

## Best practices

- Pin the root digest in every landscape and update it in the same change as the root version, reviewed like any other version bump.
- Run `resolve ocm` with `--require-digests` in CI as soon as your descriptors are fully covered. Watch `componentsWithoutDigest` in the statistics log until it reaches zero.
- Keep the digest in the same repository as the version it belongs to, so that both are reviewed together.
- Treat a digest mismatch as a security event, not a flake: do not simply re-pin the new digest without finding out why the descriptor changed.
- Use the recommended normalisation `jsonNormalisation/v4alpha3` for new digests.

## Boundaries

- Without `--require-digests`, only the root (if pinned) and references that carry a digest are checked. Existing landscapes behave as before.
- The root digest covers the root descriptor, including the digests of its references. It does not cover parts of a descriptor that normalisation excludes, such as non-signing labels.
- **Extra component references are not covered.** The label `ocm.software/ocm-gear/extra-component-references` is not part of the signature, so a registry could add entries to it without changing the root digest. Such entries are walked, but no parent holds a digest for them. Without `--require-digests` they are accepted; with it they are rejected. See [Extra Component References](extra-component-references.md).
- The same applies to references marked as excluded from signing.
- GLK verifies digests of component descriptors only. It does not verify OCM signatures and does not verify the content of resources such as OCI images or Helm charts.
- The duplicate version check can fail resolutions that used to succeed silently. Resolve it by making the descriptor tree reference one version of the component.
