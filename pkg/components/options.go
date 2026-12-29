// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package components

import (
	_ "embed"
	"fmt"
	"os"
	"path"
	"path/filepath"

	sourcev1 "github.com/fluxcd/source-controller/api/v1"
	"github.com/go-logr/logr"
	"github.com/spf13/afero"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"sigs.k8s.io/yaml"

	"github.com/gardener/gardener-landscape-kit/componentvector"
	configv1alpha1 "github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	generateoptions "github.com/gardener/gardener-landscape-kit/pkg/cmd/generate/options"
	utilscomponentvector "github.com/gardener/gardener-landscape-kit/pkg/utils/componentvector"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/files"
)

// RepositoryOptions contains repository-wide settings used before component paths are resolved.
type RepositoryOptions interface {
	// GetComponentsVector returns the component vector based on the component directory relative to GetTargetPath().
	GetComponentsVector(string) (utilscomponentvector.Interface, error)
	// GetRepoRoot returns the path on disk to the root of the repository being generated into
	// (the value the user passed as TARGET_DIR).
	GetRepoRoot() string
	// GetTargetPath returns the configured repository target directory on disk.
	// For repository settings, this is the repository root joined with base.target or landscape.target.
	GetTargetPath() string
	// GetFilesystem returns the filesystem to use.
	GetFilesystem() afero.Afero
	// GetLogger returns the logger instance.
	GetLogger() logr.Logger
	// GetMergeMode returns the configured mode to solve merge conflicts.
	GetMergeMode() configv1alpha1.MergeMode
	// GetVersionCheckMode returns the configured component version check mode.
	GetVersionCheckMode() configv1alpha1.VersionCheckMode
}

// LandscapeSettings contains repository-relative landscape information shared by resolution and generation.
type LandscapeSettings interface {
	// GetLandscapeURL returns the URL of the landscape repository.
	GetLandscapeURL() string
	// GetGitRepositoryRef returns the Git reference of the landscape repository, if configured.
	GetGitRepositoryRef() *sourcev1.GitRepositoryRef
	// GetOCIRepositoryRef returns the OCI reference of the landscape repository, if configured.
	GetOCIRepositoryRef() *sourcev1.OCIRepositoryRef
	// GetRelativeBasePath returns the landscape-side path to the base content, i.e. baseLink joined with base.target.
	GetRelativeBasePath() string
	// GetBaseLink returns the landscape-side mount path of the base repository.
	GetBaseLink() string
	// GetRelativeLandscapePath returns landscape.target — i.e. the
	// landscape directory within the landscape repository.
	GetRelativeLandscapePath() string
	// GetSourceKind returns the kind of Flux artifact source (GitRepository, OCIRepository).
	GetSourceKind() string
}

// RepositoryLandscapeOptions contains repository-wide settings for landscape generation.
type RepositoryLandscapeOptions interface {
	RepositoryOptions
	LandscapeSettings
}

// Options contains the resolved settings passed by the registry to one component.
// GetTargetPath is the component's output origin: the repository target or the repository root.
type Options interface {
	RepositoryOptions
	// GetComponentTargetDirectory returns the component directory relative to GetTargetPath().
	GetComponentTargetDirectory() string
	// GetComponentRepositoryPath returns the same output directory relative to the repository root.
	GetComponentRepositoryPath() string
}

// LandscapeOptions adds a component's resolved Kustomize base reference.
type LandscapeOptions interface {
	Options
	LandscapeSettings
	// GetRelativeBaseComponentPath returns the Kustomize reference from this component to its base.
	GetRelativeBaseComponentPath() string
}

type options struct {
	componentVector  utilscomponentvector.Interface
	repoRoot         string
	targetPath       string
	filesystem       afero.Afero
	logger           logr.Logger
	mergeMode        configv1alpha1.MergeMode
	versionCheckMode configv1alpha1.VersionCheckMode
}

// GetComponentsVector returns the component vector based on the given component dir.
func (o *options) GetComponentsVector(relativeComponentDir string) (utilscomponentvector.Interface, error) {
	return getComponentsVector(o.componentVector, o, relativeComponentDir)
}

func getComponentsVector(vector utilscomponentvector.Interface, opts RepositoryOptions, relativeComponentDir string) (utilscomponentvector.Interface, error) {
	if relativeComponentDir != "" {
		localComponents, err := readLocalComponentsFile(opts.GetFilesystem(), opts.GetLogger(), filepath.Join(opts.GetTargetPath(), relativeComponentDir))
		if err != nil {
			return nil, err
		}
		return utilscomponentvector.MergeAndValidateComponents(vector, localComponents)
	}

	return vector, nil
}

// GetRepoRoot returns the on-disk path to the root of the repository being generated into.
func (o *options) GetRepoRoot() string {
	return o.repoRoot
}

// GetTargetPath returns the configured repository target directory on disk.
func (o *options) GetTargetPath() string {
	return o.targetPath
}

// GetFilesystem returns the filesystem to use.
func (o *options) GetFilesystem() afero.Afero {
	return o.filesystem
}

// GetLogger returns the logger instance.
func (o *options) GetLogger() logr.Logger {
	return o.logger
}

// GetMergeMode returns the configured merge mode for three-way merges.
func (o *options) GetMergeMode() configv1alpha1.MergeMode {
	return o.mergeMode
}

// GetVersionCheckMode returns the configured component version check mode.
func (o *options) GetVersionCheckMode() configv1alpha1.VersionCheckMode {
	return o.versionCheckMode
}

// NewRepositoryOptions returns repository settings for `glk generate base`.
//
// opts.TargetDirPath is treated as the on-disk root of the base repository being generated into.
// The registry resolves component-specific directories relative to these settings.
func NewRepositoryOptions(opts *generateoptions.Options, fs afero.Afero) (RepositoryOptions, error) {
	repoRoot := path.Clean(opts.TargetDirPath)
	targetPath := path.Join(repoRoot, opts.Config.Repositories.Base.Target)

	var sources []overrideSource
	sources = append(sources, configuredOverrides(opts.Config.Repositories.Base.ComponentsFiles, repoRoot)...)

	componentVector, err := loadComponentVector(opts, fs, sources...)
	if err != nil {
		return nil, err
	}
	return newOptions(opts, fs, repoRoot, targetPath, componentVector), nil
}

func newOptions(opts *generateoptions.Options, fs afero.Afero, repoRoot, targetPath string, componentVector utilscomponentvector.Interface) *options {
	checkMode := configv1alpha1.VersionCheckModeStrict
	if opts.Config.VersionConfig != nil && opts.Config.VersionConfig.CheckMode != nil {
		checkMode = *opts.Config.VersionConfig.CheckMode
	}
	return &options{
		componentVector:  componentVector,
		repoRoot:         repoRoot,
		targetPath:       targetPath,
		filesystem:       files.WithWriteRoot(fs, repoRoot),
		logger:           opts.Log,
		mergeMode:        *opts.Config.MergeMode,
		versionCheckMode: checkMode,
	}
}

// overrideSource is one components.yaml override input for loadComponentVector.
type overrideSource struct {
	// path is the on-disk location of the override file.
	path string
}

// configuredOverrides resolves configured override paths against repoRoot.
// Every configured file must exist.
func configuredOverrides(paths []string, repoRoot string) []overrideSource {
	sources := make([]overrideSource, 0, len(paths))
	for _, p := range paths {
		sources = append(sources, overrideSource{path: path.Join(repoRoot, p)})
	}
	return sources
}

// loadComponentVector reads zero or more components.yaml override files (later sources override earlier ones) on top of the default component vector embedded in the binary.
// Missing configured files are errors; optional component-local files are read separately.
func loadComponentVector(opts *generateoptions.Options, fs afero.Afero, sources ...overrideSource) (utilscomponentvector.Interface, error) {
	var customComponentVectors [][]byte
	for _, s := range sources {
		componentsBytes, err := readComponentsFile(opts, fs, s)
		if err != nil {
			return nil, err
		}
		if componentsBytes != nil {
			customComponentVectors = append(customComponentVectors, componentsBytes)
		}
	}
	componentVector, err := utilscomponentvector.NewWithOverride(componentvector.DefaultComponentsYAML, customComponentVectors...)
	if err != nil {
		return nil, fmt.Errorf("failed to create component vector: %w", err)
	}
	return componentVector, nil
}

func readLocalComponentsFile(fs afero.Afero, log logr.Logger, filePath string) (*utilscomponentvector.Components, error) {
	localComponentsFilePath := path.Join(filePath, utilscomponentvector.ComponentVectorFilename)
	customBytes, err := fs.ReadFile(localComponentsFilePath)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("failed to read local components.yaml file %q: %w", localComponentsFilePath, err)
	}
	if len(customBytes) == 0 {
		return nil, nil
	}

	obj := &utilscomponentvector.Components{}
	if err := yaml.Unmarshal(customBytes, obj); err != nil {
		return nil, fmt.Errorf("failed to parse local components.yaml file %q: %w", localComponentsFilePath, err)
	}
	if errList := utilscomponentvector.ValidateComponents(obj, false, field.NewPath("")); len(errList) > 0 {
		return nil, fmt.Errorf("invalid local components.yaml file %q: %w", localComponentsFilePath, errList.ToAggregate())
	}

	log.Info("Found local component vector override file", "file", localComponentsFilePath)
	return obj, nil
}

func readComponentsFile(opts *generateoptions.Options, fs afero.Afero, src overrideSource) ([]byte, error) {
	customBytes, err := fs.ReadFile(src.path)
	if err != nil {
		return nil, fmt.Errorf("failed to read component vector override file: %w", err)
	}
	opts.Log.Info("Found custom component vector override file", "file", src.path)
	return customBytes, nil
}

type landscapeOptions struct {
	RepositoryOptions

	landscape  *configv1alpha1.LandscapeRepositoryConfig
	baseTarget string
}

// GetLandscapeURL returns the URL of the landscape repository.
func (l *landscapeOptions) GetLandscapeURL() string {
	return l.landscape.URL
}

// GetGitRepositoryRef returns the Git reference of the landscape repository, if configured.
func (l *landscapeOptions) GetGitRepositoryRef() *sourcev1.GitRepositoryRef {
	return l.landscape.GitRepositoryRef
}

// GetOCIRepositoryRef returns the OCI reference of the landscape repository, if configured.
func (l *landscapeOptions) GetOCIRepositoryRef() *sourcev1.OCIRepositoryRef {
	return l.landscape.OCIRepositoryRef
}

// GetRelativeBasePath returns the landscape-side path to the base content, i.e. landscape.baseLink joined with base.target.
func (l *landscapeOptions) GetRelativeBasePath() string {
	return path.Join(l.landscape.BaseLink, l.baseTarget)
}

// GetBaseLink returns the landscape-side mount path of the base repository.
func (l *landscapeOptions) GetBaseLink() string { return l.landscape.BaseLink }

// GetRelativeLandscapePath returns landscape.target
// This is the landscape directory within the landscape repository.
func (l *landscapeOptions) GetRelativeLandscapePath() string {
	return l.landscape.Target
}

// GetSourceKind returns the kind of Flux artifact source (GitRepository, OCIRepository).
func (l *landscapeOptions) GetSourceKind() string {
	if l.landscape.OCIRepositoryRef != nil {
		return sourcev1.OCIRepositoryKind
	}
	return sourcev1.GitRepositoryKind
}

// NewRepositoryLandscapeOptions returns repository settings for landscape generation.
//
// opts.TargetDirPath is the on-disk root of the landscape repository.
// Both the base and the landscape components files are read from inside this repository, as specified in the configuration:
// base componentsFiles are relative to landscape.baseLink; landscape componentsFiles are relative to the landscape repository root.
// The landscape override is applied last so it takes precedence.
func NewRepositoryLandscapeOptions(opts *generateoptions.Options, fs afero.Afero) (RepositoryLandscapeOptions, error) {
	repoRoot := path.Clean(opts.TargetDirPath)
	landscape := opts.Config.Repositories.Landscape
	base := opts.Config.Repositories.Base

	var sources []overrideSource
	sources = append(sources, configuredOverrides(opts.Config.Repositories.Base.ComponentsFiles, path.Join(repoRoot, landscape.BaseLink))...)
	sources = append(sources, configuredOverrides(landscape.ComponentsFiles, repoRoot)...)

	componentVector, err := loadComponentVector(opts, fs, sources...)
	if err != nil {
		return nil, err
	}

	return &landscapeOptions{
		RepositoryOptions: newOptions(opts, fs, repoRoot, path.Join(repoRoot, landscape.Target), componentVector),
		landscape:         landscape,
		baseTarget:        base.Target,
	}, nil
}
