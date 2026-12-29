apiVersion: landscape.config.gardener.cloud/v1alpha1
kind: LandscapeKitConfiguration
# ocm:
#   repositories:
#   - <repo-url>
#   rootComponent:
#     name: <component-name>
#     version: <component-version>
#     # optional: pin the descriptor digest (logged by `glk resolve ocm` if unset)
#     digest:
#       hashAlgorithm: SHA-256
#       normalisationAlgorithm: jsonNormalisation/v4alpha3
#       value: <hex-digest>
#   originalRefs: true
#   ignoreMissingComponents: false
# repositories:
#   base:
#     target: ./base
#     componentsFiles:
#     - components.yaml
#     - custom-components.yaml
#   landscape:
#     url: https://github.com/<org>/<repo> # or: oci://<oci-registry-url>/<repo-name>
#     # Specify either gitRepositoryRef or ociRepositoryRef (mutually exclusive).
#     gitRepositoryRef:
#       branch: <branch-name>
#       tag: <tag-name>
#     ociRepositoryRef:
#       tag: <tag-name>
#       digest: sha256:<hex-digest>
#     baseLink: ./
#     target: ./
#     componentsFiles:
#     - components.yaml
#     - custom-components.yaml
# components:
{{- range .Components}}
# - name: {{.}}
{{- end}}
# versionConfig:
#   defaultVersionsUpdateStrategy: ReleaseBranch
#   checkMode: Strict # or Warning
# mergeMode: Hint
