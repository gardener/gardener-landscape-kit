// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"encoding/hex"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/Masterminds/semver/v3"
	sourcev1 "github.com/fluxcd/source-controller/api/v1"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"ocm.software/open-component-model/bindings/go/descriptor/normalisation/algorithms"
	jsonv1 "ocm.software/open-component-model/bindings/go/descriptor/normalisation/json/v1"
	"ocm.software/open-component-model/bindings/go/descriptor/normalisation/json/v4alpha1"
	"ocm.software/open-component-model/bindings/go/descriptor/normalisation/json/v4alpha2"
	"ocm.software/open-component-model/bindings/go/descriptor/normalisation/json/v4alpha3"

	configv1alpha1 "github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/files"
)

// ValidateLandscapeKitConfiguration validates the given LandscapeKitConfiguration.
func ValidateLandscapeKitConfiguration(conf *configv1alpha1.LandscapeKitConfiguration) field.ErrorList {
	allErrs := field.ErrorList{}

	if conf.OCM != nil {
		allErrs = append(allErrs, ValidateOCMConfig(conf.OCM, field.NewPath("ocm"))...)
	}

	if conf.Repositories != nil {
		allErrs = append(allErrs, validateRepositories(conf.Repositories, field.NewPath("repositories"))...)
	}

	if len(conf.Components) > 0 {
		allErrs = append(allErrs, validateComponentsConfiguration(conf.Components, field.NewPath("components"))...)
	}

	if conf.VersionConfig != nil {
		allErrs = append(allErrs, ValidateVersionConfig(conf.VersionConfig, field.NewPath("versionConfig"))...)
	}

	if conf.MergeMode != nil && !slices.Contains(configv1alpha1.AllowedMergeModes, string(*conf.MergeMode)) {
		allErrs = append(allErrs, field.NotSupported(field.NewPath("mergeMode"), *conf.MergeMode, configv1alpha1.AllowedMergeModes))
	}

	return allErrs
}

func validateComponentsConfiguration(compConf []configv1alpha1.ComponentConfiguration, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	foundComponents := sets.New[string]()
	for i, comp := range compConf {
		if comp.TargetDirectory != "" && (comp.Name == "flux" || comp.Name == "github") {
			allErrs = append(allErrs, field.Forbidden(fldPath.Index(i).Child("targetDirectory"), "target directory overrides are not supported for component "+comp.Name))
		} else if directory := comp.TargetDirectory; directory != "" {
			if err := files.ValidateRelativeDirectory(directory, true); err != nil {
				allErrs = append(allErrs, field.Invalid(fldPath.Index(i).Child("targetDirectory"), directory, err.Error()))
			}
		}
		if strings.TrimSpace(comp.Name) == "" {
			allErrs = append(allErrs, field.Required(fldPath.Index(i).Child("name"), "component name must not be empty"))
			continue
		}
		if foundComponents.Has(comp.Name) {
			allErrs = append(allErrs, field.Duplicate(fldPath.Index(i).Child("name"), comp.Name))
		}
		foundComponents.Insert(comp.Name)
	}

	return allErrs
}

func validateRepositories(repos *configv1alpha1.RepositoriesConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if repos.Base != nil {
		basePath := fldPath.Child("base")
		allErrs = append(allErrs, validateRepositoryPath(repos.Base.Target, basePath.Child("target"))...)
		allErrs = append(allErrs, validateComponentsFiles(repos.Base.ComponentsFiles, basePath.Child("componentsFiles"))...)
	}

	if repos.Landscape != nil {
		lsPath := fldPath.Child("landscape")

		hasGitRef := repos.Landscape.GitRepositoryRef != nil
		hasOCIRef := repos.Landscape.OCIRepositoryRef != nil

		switch {
		case hasGitRef && hasOCIRef:
			allErrs = append(allErrs, field.Forbidden(lsPath, "gitRepositoryRef and ociRepositoryRef are mutually exclusive"))
			allErrs = append(allErrs, validateLandscapeURL(repos.Landscape.URL, "", lsPath.Child("url"))...)
			allErrs = append(allErrs, validateGitRepositoryRef(repos.Landscape.GitRepositoryRef, lsPath.Child("gitRepositoryRef"))...)
			allErrs = append(allErrs, validateOCIRepositoryRef(repos.Landscape.OCIRepositoryRef, lsPath.Child("ociRepositoryRef"))...)
		case hasGitRef:
			allErrs = append(allErrs, validateLandscapeURL(repos.Landscape.URL, sourcev1.GitRepositoryKind, lsPath.Child("url"))...)
			allErrs = append(allErrs, validateGitRepositoryRef(repos.Landscape.GitRepositoryRef, lsPath.Child("gitRepositoryRef"))...)
		case hasOCIRef:
			allErrs = append(allErrs, validateLandscapeURL(repos.Landscape.URL, sourcev1.OCIRepositoryKind, lsPath.Child("url"))...)
			allErrs = append(allErrs, validateOCIRepositoryRef(repos.Landscape.OCIRepositoryRef, lsPath.Child("ociRepositoryRef"))...)
		default:
			sourceKind := configv1alpha1.SourceKind(strings.TrimSpace(string(repos.Landscape.Kind)))
			if sourceKind != "" && sourceKind != configv1alpha1.KindGitRepository && sourceKind != configv1alpha1.KindOCIRepository {
				allErrs = append(allErrs, field.NotSupported(lsPath.Child("kind"), sourceKind, []string{string(configv1alpha1.KindGitRepository), string(configv1alpha1.KindOCIRepository)}))
			}

			expectedKind := string(sourceKind)
			if expectedKind == "" {
				expectedKind = sourcev1.GitRepositoryKind
			}
			allErrs = append(allErrs, validateLandscapeURL(repos.Landscape.URL, expectedKind, lsPath.Child("url"))...)

			if sourceKind == configv1alpha1.KindOCIRepository && repos.Landscape.Ref.Branch != nil && strings.TrimSpace(*repos.Landscape.Ref.Branch) != "" {
				allErrs = append(allErrs, field.Forbidden(lsPath.Child("ref.branch"), "must not be set for kind "+string(configv1alpha1.KindOCIRepository)))
			}

			allErrs = append(allErrs, validateSourceRef(&repos.Landscape.Ref, lsPath.Child("ref"))...)
		}

		if strings.TrimSpace(repos.Landscape.BaseLink) == "" {
			allErrs = append(allErrs, field.Required(lsPath.Child("baseLink"), "baseLink must be specified"))
		} else {
			allErrs = append(allErrs, validateRepositoryPath(repos.Landscape.BaseLink, lsPath.Child("baseLink"))...)
		}

		allErrs = append(allErrs, validateRepositoryPath(repos.Landscape.Target, lsPath.Child("target"))...)

		allErrs = append(allErrs, validateComponentsFiles(repos.Landscape.ComponentsFiles, lsPath.Child("componentsFiles"))...)
	}

	return allErrs
}

func validateRepositoryPath(directory string, fldPath *field.Path) field.ErrorList {
	invalid := path.IsAbs(directory) || strings.ContainsRune(directory, '\\')
	for _, character := range directory {
		invalid = invalid || unicode.IsControl(character)
	}
	for segment := range strings.SplitSeq(directory, "/") {
		invalid = invalid || segment == ".." || segment == ".git" || segment == files.GLKSystemDirName
	}
	if invalid {
		return field.ErrorList{field.Invalid(fldPath, directory, "must be a relative path within the repository without parent traversal, .git or .glk segments, backslashes, or control characters")}
	}
	return nil
}

func validateComponentsFiles(paths []string, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	for i, p := range paths {
		switch {
		case strings.TrimSpace(p) == "":
			allErrs = append(allErrs, field.Invalid(fldPath.Index(i), p, "override path must not be empty"))
		case path.IsAbs(p):
			allErrs = append(allErrs, field.Invalid(fldPath.Index(i), p, "override path must be relative to the repository root"))
		}
	}
	return allErrs
}

func validateSourceRef(ref *configv1alpha1.SourceRef, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if ref.Branch != nil {
		if err := validateSourceRefValue("branch", *ref.Branch); err != nil {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("branch"), *ref.Branch, err.Error()))
		}
	}

	if ref.Tag != nil {
		if err := validateSourceRefValue("tag", *ref.Tag); err != nil {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("tag"), *ref.Tag, err.Error()))
		}
	}

	if ref.Commit != nil {
		if err := validateSourceRefValue("commit SHA", *ref.Commit); err != nil {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("commit"), *ref.Commit, err.Error()))
		}
	}

	if ref.Branch == nil && ref.Tag == nil && ref.Commit == nil {
		allErrs = append(allErrs, field.Required(fldPath, "reference must not be empty"))
	}

	return allErrs
}

var (
	landscapeURLRegex     = regexp.MustCompile(`^[A-Za-z0-9._~:/?@!$&()*+,;=%\[\]-]+$`)
	sourceRefNameRegex    = regexp.MustCompile(`^[A-Za-z0-9_+]([A-Za-z0-9._/+-]*[A-Za-z0-9_+-])?$`)
	gitRefNameRegex       = regexp.MustCompile(`^[A-Za-z0-9_+]([A-Za-z0-9._/+-]*[A-Za-z0-9_+-])?$`)
	commitSHARegex        = regexp.MustCompile(`^[0-9a-fA-F]+$`)
	semverConstraintRegex = regexp.MustCompile(`^[A-Za-z0-9._~^<>=!*|, +-]+$`)
	ociTagRegex           = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)
	ociDigestRegex        = regexp.MustCompile(`^(sha256:[0-9a-f]{64}|sha384:[0-9a-f]{96}|sha512:[0-9a-f]{128})$`)
)

func validateGitRepositoryRef(ref *sourcev1.GitRepositoryRef, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if ref.Branch != "" {
		if err := validateGitRefName("branch", ref.Branch); err != nil {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("branch"), ref.Branch, err.Error()))
		}
	}

	if ref.Tag != "" {
		if err := validateGitRefName("tag", ref.Tag); err != nil {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("tag"), ref.Tag, err.Error()))
		}
	}

	if ref.SemVer != "" {
		if err := validateSemVerConstraint(ref.SemVer); err != nil {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("semver"), ref.SemVer, err.Error()))
		}
	}

	if ref.Name != "" {
		if err := validateGitRefName("name", ref.Name); err != nil {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("name"), ref.Name, err.Error()))
		}
	}

	if ref.Commit != "" {
		if err := validateCommitSHA(ref.Commit); err != nil {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("commit"), ref.Commit, err.Error()))
		}
	}

	if ref.Branch == "" && ref.Tag == "" && ref.SemVer == "" && ref.Name == "" && ref.Commit == "" {
		allErrs = append(allErrs, field.Required(fldPath, "at least one reference field (branch, tag, semver, name, or commit) must be specified"))
	}

	return allErrs
}

func validateOCIRepositoryRef(ref *sourcev1.OCIRepositoryRef, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if ref.Digest != "" {
		if !ociDigestRegex.MatchString(ref.Digest) {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("digest"), ref.Digest, "digest must be a valid OCI digest (e.g. sha256:<64-lowercase-hex>)"))
		}
	}

	if ref.SemVer != "" {
		if err := validateSemVerConstraint(ref.SemVer); err != nil {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("semver"), ref.SemVer, err.Error()))
		}
	}

	if ref.SemverFilter != "" {
		if ref.SemVer == "" {
			allErrs = append(allErrs, field.Forbidden(fldPath.Child("semverFilter"), "must only be set together with semver"))
		} else if err := validateSemverFilter(ref.SemverFilter); err != nil {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("semverFilter"), ref.SemverFilter, err.Error()))
		}
	}

	if ref.Tag != "" {
		if !ociTagRegex.MatchString(ref.Tag) {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("tag"), ref.Tag, "tag must be a valid OCI tag matching [A-Za-z0-9_][A-Za-z0-9._-]{0,127}"))
		}
	}

	if ref.Digest == "" && ref.SemVer == "" && ref.Tag == "" {
		allErrs = append(allErrs, field.Required(fldPath, "at least one reference field (digest, semver, or tag) must be specified"))
	}

	return allErrs
}

func validateLandscapeURL(rawURL string, sourceKind string, fldPath *field.Path) field.ErrorList {
	if strings.TrimSpace(rawURL) == "" {
		return field.ErrorList{field.Required(fldPath, "url must be specified")}
	}

	if !landscapeURLRegex.MatchString(rawURL) {
		return field.ErrorList{field.Invalid(fldPath, rawURL, "must be a single-line URL without whitespace, control characters, quotes, backslashes, or fragments")}
	}

	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return field.ErrorList{field.Invalid(fldPath, rawURL, "must be a valid URL")}
	}

	switch sourceKind {
	case sourcev1.GitRepositoryKind:
		if u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "ssh" {
			return field.ErrorList{field.Invalid(fldPath, rawURL, "must have http(s) or ssh scheme")}
		}
	case sourcev1.OCIRepositoryKind:
		if u.Scheme != "oci" {
			return field.ErrorList{field.Invalid(fldPath, rawURL, "must have oci scheme")}
		}
	case "":
		if u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "ssh" && u.Scheme != "oci" {
			return field.ErrorList{field.Invalid(fldPath, rawURL, "must have http(s), ssh, or oci scheme")}
		}
	}

	return nil
}

func validateGitRefName(key, value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%s must not be empty", key)
	}

	if !gitRefNameRegex.MatchString(value) || strings.Contains(value, "..") || strings.Contains(value, "//") {
		return fmt.Errorf("%s must be a valid single-line Git reference without whitespace or YAML-significant characters", key)
	}

	return nil
}

func validateCommitSHA(value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("commit SHA must not be empty")
	}

	if !commitSHARegex.MatchString(value) {
		return fmt.Errorf("commit SHA must contain only hexadecimal characters")
	}

	return nil
}

func validateSemVerConstraint(value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("semver must not be empty")
	}

	if !semverConstraintRegex.MatchString(value) {
		return fmt.Errorf("semver must be a valid single-line SemVer constraint without control or YAML-significant characters")
	}

	if _, err := semver.NewConstraint(value); err != nil {
		return fmt.Errorf("semver must be a valid SemVer constraint: %w", err)
	}

	return nil
}

func validateSemverFilter(value string) error {
	const (
		lineBreak          = '\u2028'
		paragraphSeparator = '\u2029'
	)

	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("semverFilter must not be empty")
	}

	for _, r := range value {
		if unicode.IsControl(r) || r == lineBreak || r == paragraphSeparator {
			return fmt.Errorf("semverFilter must be a single-line regular expression without control or line-separator characters")
		}
	}

	if _, err := regexp.Compile(value); err != nil {
		return fmt.Errorf("semverFilter must be a valid regular expression: %w", err)
	}

	return nil
}

func validateSourceRefValue(key, value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%s must not be empty", key)
	}

	switch key {
	case "commit SHA":
		if !commitSHARegex.MatchString(value) {
			return fmt.Errorf("commit SHA must contain only hexadecimal characters")
		}
		return nil
	case "branch", "tag":
		if !sourceRefNameRegex.MatchString(value) || strings.Contains(value, "..") || strings.Contains(value, "//") {
			return fmt.Errorf("%s must be a valid single-line reference without whitespace or YAML-significant characters", key)
		}
		return nil
	default:
		return fmt.Errorf("unsupported reference field %q", key)
	}
}

// ValidateOCMConfig validates the given OCMConfig.
func ValidateOCMConfig(conf *configv1alpha1.OCMConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	allErrs = append(allErrs, validateOCMComponent(conf.RootComponent, fldPath.Child("rootComponent"))...)

	if len(conf.Repositories) == 0 {
		allErrs = append(allErrs, field.Required(fldPath.Child("repositories"), "at least one OCI repository must be specified in config file"))
	}

	for i, repo := range conf.Repositories {
		repoURL, err := url.Parse(repo)
		if err != nil || (repoURL != nil && len(repoURL.Host) == 0) {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("repositories").Index(i), repo, "must be a valid URL"))
		}
	}

	return allErrs
}

func validateOCMComponent(conf configv1alpha1.OCMComponent, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if strings.TrimSpace(conf.Name) == "" {
		allErrs = append(allErrs, field.Required(fldPath.Child("name"), "component name is required in config file"))
	} else if len(strings.Split(conf.Name, "/")) == 1 {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("name"), conf.Name, "component name must be qualified (format 'example.com/my-org/my-root-component:1.23.4')"))
	}
	if strings.TrimSpace(conf.Version) == "" {
		allErrs = append(allErrs, field.Required(fldPath.Child("version"), "component version is required in config file"))
	}
	if conf.Digest != nil {
		allErrs = append(allErrs, validateOCMDigest(*conf.Digest, fldPath.Child("digest"))...)
	}

	return allErrs
}

// supportedNormalisationAlgorithms are the OCM normalisation algorithms a digest can be verified with, the default first.
var supportedNormalisationAlgorithms = []string{
	v4alpha3.Algorithm,
	v4alpha2.Algorithm,
	v4alpha1.Algorithm,
	algorithms.LegacyV3,
	jsonv1.Algorithm, //nolint:staticcheck // deprecated, but still valid for verifying legacy gardener/cc-utils digests
}

func validateOCMDigest(digest configv1alpha1.OCMDigest, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if _, err := algorithms.Hash(digest.HashAlgorithm); err != nil {
		allErrs = append(allErrs, field.NotSupported(fldPath.Child("hashAlgorithm"), digest.HashAlgorithm, []string{"SHA-256", "SHA-512"}))
	}
	if !slices.Contains(supportedNormalisationAlgorithms, digest.NormalisationAlgorithm) {
		allErrs = append(allErrs, field.NotSupported(fldPath.Child("normalisationAlgorithm"), digest.NormalisationAlgorithm, supportedNormalisationAlgorithms))
	}
	if _, err := hex.DecodeString(digest.Value); err != nil || digest.Value == "" {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("value"), digest.Value, "must be a non-empty hex encoded digest"))
	}

	return allErrs
}

// ValidateVersionConfig validates the given VersionConfiguration.
func ValidateVersionConfig(conf *configv1alpha1.VersionConfiguration, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if conf.DefaultVersionsUpdateStrategy != nil && !slices.Contains(configv1alpha1.AllowedDefaultVersionsUpdateStrategies, string(*conf.DefaultVersionsUpdateStrategy)) {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("defaultVersionsUpdateStrategy"), *conf.DefaultVersionsUpdateStrategy, "allowed values are: "+strings.Join(configv1alpha1.AllowedDefaultVersionsUpdateStrategies, ", ")))
	}

	if conf.CheckMode != nil && !slices.Contains(configv1alpha1.AllowedVersionCheckModes, string(*conf.CheckMode)) {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("checkMode"), *conf.CheckMode, "allowed values are: "+strings.Join(configv1alpha1.AllowedVersionCheckModes, ", ")))
	}

	return allErrs
}
