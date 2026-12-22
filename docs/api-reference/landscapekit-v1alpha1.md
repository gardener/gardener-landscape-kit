# API Reference

## Packages
- [landscape.config.gardener.cloud/v1alpha1](#landscapeconfiggardenercloudv1alpha1)


## landscape.config.gardener.cloud/v1alpha1




#### BaseRepositoryConfig



BaseRepositoryConfig configures the base repository.



_Appears in:_
- [RepositoriesConfig](#repositoriesconfig)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `target` _string_ | Target is the directory of the base content within the base repository.<br />Defaults to "./" if not specified. |  | Optional: \{\} <br /> |
| `componentsFiles` _string array_ | ComponentsFiles lists additional components.yaml files layered on top of the in-repo base components.yaml.<br />Applied in declared order; later entries win. |  | Optional: \{\} <br /> |


#### ComponentConfiguration



ComponentConfiguration contains configuration properties for an enabled component.



_Appears in:_
- [LandscapeKitConfiguration](#landscapekitconfiguration)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `name` _string_ | Name is the name of the component to enable. |  |  |
| `targetDirectory` _string_ | TargetDirectory overrides the component's directory relative to components/ under the base or landscape target.<br />If empty, the default is used. Not supported for flux or github. |  | Optional: \{\} <br /> |


#### DefaultVersionsUpdateStrategy

_Underlying type:_ _string_

DefaultVersionsUpdateStrategy controls whether the versions in the default components vector should be updated from the release branch on generate.



_Appears in:_
- [VersionConfiguration](#versionconfiguration)

| Field | Description |
| --- | --- |
| `ReleaseBranch` | DefaultVersionsUpdateStrategyReleaseBranch indicates that the versions in the default vector should be updated from the release branch on generate.<br /> |
| `Disabled` | DefaultVersionsUpdateStrategyDisabled indicates that the versions in the default vector should not be updated on generate.<br /> |




#### LandscapeRepositoryConfig



LandscapeRepositoryConfig configures the landscape repository.



_Appears in:_
- [RepositoriesConfig](#repositoriesconfig)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `url` _string_ | URL of the landscape source repository (http/s or ssh for Git, oci for OCI). |  | Required: \{\} <br /> |
| `ref` _[SourceRef](#sourceref)_ | Ref to check out (branch / tag / commit). |  | Required: \{\} <br /> |
| `kind` _[SourceKind](#sourcekind)_ | Kind is the Flux artifact source (GitRepository, OCIRepository).<br />Defaults to "GitRepository" if not specified. |  | Optional: \{\} <br /> |
| `baseLink` _string_ | BaseLink is the path inside the landscape repository where the base repository's root is mounted (e.g. via a Git submodule).<br />The base content is located at path.Join(baseLink, repositories.base.target). |  | Required: \{\} <br /> |
| `target` _string_ | Target is the landscape directory within the landscape repository.<br />Defaults to "./" if not specified. |  | Optional: \{\} <br /> |
| `componentsFiles` _string array_ | ComponentsFiles lists additional components.yaml files layered on top of the in-repo landscape components.yaml during `generate landscape`.<br />Applied in declared order; later entries win. |  | Optional: \{\} <br /> |


#### MergeMode

_Underlying type:_ _string_

MergeMode controls how operator overwrites are handled during three-way merge.



_Appears in:_
- [LandscapeKitConfiguration](#landscapekitconfiguration)

| Field | Description |
| --- | --- |
| `Hint` | MergeModeHint annotates operator-overwritten values with a comment showing the current GLK default.<br /> |
| `Silent` | MergeModeSilent retains operator overwrites without annotation.<br /> |


#### OCMComponent



OCMComponent specifies a OCM component.



_Appears in:_
- [OCMConfig](#ocmconfig)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `name` _string_ |  |  |  |
| `version` _string_ |  |  |  |
| `digest` _[OCMDigest](#ocmdigest)_ | Digest optionally pins the digest of the component descriptor.<br />If set, resolution fails if the descriptor fetched from the repository does not match. |  | Optional: \{\} <br /> |


#### OCMConfig



OCMConfig contains information about root component.



_Appears in:_
- [LandscapeKitConfiguration](#landscapekitconfiguration)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `repositories` _string array_ | Repositories is a map from repository name to URL. |  |  |
| `rootComponent` _[OCMComponent](#ocmcomponent)_ | RootComponent is the configuration of the root component. |  |  |
| `originalRefs` _boolean_ | OriginalRefs is a flag to output original image references in the image vectors. |  |  |
| `ignoreMissingComponents` _boolean_ | IgnoreMissingComponents indicates whether to ignore missing components during resolution. |  | Optional: \{\} <br /> |


#### OCMDigest



OCMDigest is the digest of a normalised OCM component descriptor.



_Appears in:_
- [OCMComponent](#ocmcomponent)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `hashAlgorithm` _string_ | HashAlgorithm is the hash algorithm, either `SHA-256` or `SHA-512`. |  |  |
| `normalisationAlgorithm` _string_ | NormalisationAlgorithm is the OCM normalisation algorithm used to compute the digest.<br />Supported: `jsonNormalisation/v4alpha3` (recommended, OCM default), `jsonNormalisation/v4alpha2`,<br />`jsonNormalisation/v4alpha1`, `jsonNormalisation/v3` (legacy alias of v4alpha2) and<br />`jsonNormalisation/v1` (legacy gardener/cc-utils format). |  |  |
| `value` _string_ | Value is the hex encoded digest. |  |  |


#### RepositoriesConfig



RepositoriesConfig describes the base and landscape repositories.
All paths inside each section are relative to that repository's root.



_Appears in:_
- [LandscapeKitConfiguration](#landscapekitconfiguration)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `base` _[BaseRepositoryConfig](#baserepositoryconfig)_ | Base configures the base repository. |  | Optional: \{\} <br /> |
| `landscape` _[LandscapeRepositoryConfig](#landscaperepositoryconfig)_ | Landscape configures the landscape repository. |  | Optional: \{\} <br /> |


#### SourceKind

_Underlying type:_ _string_

SourceKind is the Flux artifact source kind.



_Appears in:_
- [LandscapeRepositoryConfig](#landscaperepositoryconfig)



#### SourceRef



SourceRef specifies the repository reference to resolve and checkout.



_Appears in:_
- [LandscapeRepositoryConfig](#landscaperepositoryconfig)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `branch` _string_ | Branch to check out, defaults to 'main' if no other field is defined. |  | Optional: \{\} <br /> |
| `tag` _string_ | Tag to check out, takes precedence over Branch. |  | Optional: \{\} <br /> |
| `commit` _string_ | Commit SHA to check out, takes precedence over all reference fields. |  | Optional: \{\} <br /> |


#### VersionCheckMode

_Underlying type:_ _string_

VersionCheckMode controls the behavior when the tool version doesn't match the GLK
component version or an enabled component's vector version violates its supported range.



_Appears in:_
- [VersionConfiguration](#versionconfiguration)

| Field | Description |
| --- | --- |
| `Strict` | VersionCheckModeStrict indicates that version mismatches should cause an error.<br /> |
| `Warning` | VersionCheckModeWarning indicates that version mismatches should only log a warning.<br /> |


#### VersionConfiguration



VersionConfiguration contains configuration for versioning.



_Appears in:_
- [LandscapeKitConfiguration](#landscapekitconfiguration)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `defaultVersionsUpdateStrategy` _[DefaultVersionsUpdateStrategy](#defaultversionsupdatestrategy)_ | UpdateStrategy determines whether the versions in the default vector should be updated from the release branch on resolve.<br />Possible values are "Disabled" (default) and "ReleaseBranch". |  | Optional: \{\} <br /> |
| `checkMode` _[VersionCheckMode](#versioncheckmode)_ | CheckMode determines the behavior when the tool version doesn't match the gardener-landscape-kit version in the component vector,<br />or an enabled component's vector version is missing, invalid, or outside its supported range.<br />Possible values are "Strict" (default) and "Warning".<br />In strict mode, version mismatches cause errors. In warning mode, only warnings are logged. |  | Optional: \{\} <br /> |


