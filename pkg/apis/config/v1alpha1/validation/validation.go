// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"net/url"
	"path"
	"slices"
	"strings"
	"unicode"

	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/apimachinery/pkg/util/validation/field"

	configv1alpha1 "github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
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
		allErrs = append(allErrs, ValidateComponentsConfiguration(conf.Components, field.NewPath("components"))...)
	}

	if conf.VersionConfig != nil {
		allErrs = append(allErrs, ValidateVersionConfig(conf.VersionConfig, field.NewPath("versionConfig"))...)
	}

	if conf.MergeMode != nil && !slices.Contains(configv1alpha1.AllowedMergeModes, string(*conf.MergeMode)) {
		allErrs = append(allErrs, field.NotSupported(field.NewPath("mergeMode"), *conf.MergeMode, configv1alpha1.AllowedMergeModes))
	}

	return allErrs
}

// ValidateComponentsConfiguration validates enabled component names and target directories.
func ValidateComponentsConfiguration(compConf []configv1alpha1.ComponentConfiguration, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	foundComponents := sets.New[string]()
	for i, comp := range compConf {
		if comp.TargetDirectory != "" && (comp.Name == "flux" || comp.Name == "github") {
			allErrs = append(allErrs, field.Forbidden(fldPath.Index(i).Child("targetDirectory"), "target directory overrides are not supported for component "+comp.Name))
		} else if directory := comp.TargetDirectory; directory != "" {
			invalid := path.IsAbs(directory) || path.Clean(directory) == "." || strings.TrimSpace(directory) == "" || strings.ContainsRune(directory, '\\')
			for _, character := range directory {
				invalid = invalid || unicode.IsControl(character)
			}
			// Allow "." for normalization, but reject all other dot-prefixed segments.
			for segment := range strings.SplitSeq(directory, "/") {
				if segment != "." && strings.HasPrefix(segment, ".") {
					invalid = true
				}
			}
			if invalid {
				allErrs = append(allErrs, field.Invalid(fldPath.Index(i).Child("targetDirectory"), directory, "must name a subdirectory within components/ without parent traversal, hidden (dot-prefixed) directory segments, backslashes, or control characters"))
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

		sourceKind := configv1alpha1.SourceKind(strings.TrimSpace(string(repos.Landscape.Kind)))
		if sourceKind != "" && sourceKind != configv1alpha1.KindGitRepository && sourceKind != configv1alpha1.KindOCIRepository {
			allErrs = append(allErrs, field.NotSupported(lsPath.Child("kind"), sourceKind, []string{string(configv1alpha1.KindGitRepository), string(configv1alpha1.KindOCIRepository)}))
		}

		if strings.TrimSpace(repos.Landscape.URL) == "" {
			allErrs = append(allErrs, field.Required(lsPath.Child("url"), "url must be specified"))
		} else {
			u, err := url.Parse(repos.Landscape.URL)
			if err != nil {
				allErrs = append(allErrs, field.Invalid(lsPath.Child("url"), repos.Landscape.URL, "must be a valid URL"))
			} else if sourceKind == configv1alpha1.KindGitRepository && u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "ssh" {
				allErrs = append(allErrs, field.Invalid(lsPath.Child("url"), repos.Landscape.URL, "must have http(s) or ssh scheme"))
			} else if sourceKind == configv1alpha1.KindOCIRepository && u.Scheme != "oci" {
				allErrs = append(allErrs, field.Invalid(lsPath.Child("url"), repos.Landscape.URL, "must have oci scheme"))
			}
		}

		if sourceKind == configv1alpha1.KindOCIRepository && repos.Landscape.Ref.Branch != nil && strings.TrimSpace(*repos.Landscape.Ref.Branch) != "" {
			allErrs = append(allErrs, field.Forbidden(lsPath.Child("ref.branch"), "must not be set for kind "+string(configv1alpha1.KindOCIRepository)))
		}

		allErrs = append(allErrs, validateSourceRef(&repos.Landscape.Ref, lsPath.Child("ref"))...)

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
		invalid = invalid || segment == ".." || segment == ".git" || segment == ".glk"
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

	if ref.Branch != nil && strings.TrimSpace(*ref.Branch) == "" {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("branch"), *ref.Branch, "branch must not be empty"))
	}

	if ref.Tag != nil && strings.TrimSpace(*ref.Tag) == "" {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("tag"), *ref.Tag, "tag must not be empty"))
	}

	if ref.Commit != nil && strings.TrimSpace(*ref.Commit) == "" {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("commit"), *ref.Commit, "commit SHA must not be empty"))
	}

	if ref.Branch == nil && ref.Tag == nil && ref.Commit == nil {
		allErrs = append(allErrs, field.Required(fldPath, "reference must not be empty"))
	}

	return allErrs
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
