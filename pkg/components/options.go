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

	"github.com/go-logr/logr"
	"github.com/spf13/afero"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"sigs.k8s.io/yaml"

	"github.com/gardener/gardener-landscape-kit/componentvector"
	configv1alpha1 "github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	generateoptions "github.com/gardener/gardener-landscape-kit/pkg/cmd/generate/options"
	utilscomponentvector "github.com/gardener/gardener-landscape-kit/pkg/utils/componentvector"
)

// Options is an interface for options passed to components for generating.
type Options interface {
	// GetComponentsVector returns the component vector based on the given component dir.
	GetComponentsVector(string) (utilscomponentvector.Interface, error)
	// GetRepoRoot returns the path on disk to the root of the repository being generated into
	// (the value the user passed as TARGET_DIR).
	GetRepoRoot() string
	// GetTargetPath returns the path the component should write its content into.
	// This is the repository root joined with the repository-relative target (base.target or landscape.target).
	GetTargetPath() string
	// GetComponentTargetDirectory returns the configured target directory, or defaultDirectory if no override is set.
	// The returned path is relative to GetTargetPath().
	GetComponentTargetDirectory(name, defaultDirectory string) string
	// GetComponentTargetDirectories returns the explicitly configured component target directories.
	GetComponentTargetDirectories() map[string]string
	// GetFilesystem returns the filesystem to use.
	GetFilesystem() afero.Afero
	// GetLogger returns the logger instance.
	GetLogger() logr.Logger
	// GetMergeMode returns the configured mode to solve merge conflicts.
	GetMergeMode() configv1alpha1.MergeMode
}

// LandscapeOptions is an interface for options passed to components for generating the landscape.
type LandscapeOptions interface {
	Options

	// GetLandscapeURL returns the URL of the landscape git repository.
	GetLandscapeURL() string
	// GetLandscapeRef returns the git reference of the landscape repository.
	GetLandscapeRef() configv1alpha1.SourceRef
	// GetRelativeBasePath returns the landscape-side path to the base content, i.e. baseLink joined with base.target.
	GetRelativeBasePath() string
	// GetRelativeLandscapePath returns landscape.target — i.e. the
	// landscape directory within the landscape repository.
	GetRelativeLandscapePath() string
	// GetRelativeBaseComponentPath returns the path from a landscape
	// component directory to the corresponding base component directory,
	// suitable for kustomize "resources:" entries. componentDir is the
	// component-specific path beneath the repository target (e.g. "components/gardener/garden").
	GetRelativeBaseComponentPath(componentDir string) string
	// GetSourceKind returns the kind of Flux artifact source (GitRepository, OCIRepository).
	GetSourceKind() configv1alpha1.SourceKind
}

type options struct {
	componentVector            utilscomponentvector.Interface
	repoRoot                   string
	targetPath                 string
	filesystem                 afero.Afero
	logger                     logr.Logger
	mergeMode                  configv1alpha1.MergeMode
	componentTargetDirectories map[string]string
}

// GetComponentsVector returns the component vector based on the given component dir.
func (o *options) GetComponentsVector(relativeComponentDir string) (utilscomponentvector.Interface, error) {
	if relativeComponentDir != "" {
		localComponents, err := readLocalComponentsFile(o.filesystem, o.logger, filepath.Join(o.GetTargetPath(), relativeComponentDir))
		if err != nil {
			return nil, err
		}
		return utilscomponentvector.MergeAndValidateComponents(o.componentVector, localComponents)
	}

	return o.componentVector, nil
}

// GetRepoRoot returns the on-disk path to the root of the repository being generated into.
func (o *options) GetRepoRoot() string {
	return o.repoRoot
}

// GetTargetPath returns the path the component should write its content into.
func (o *options) GetTargetPath() string {
	return o.targetPath
}

func (o *options) GetComponentTargetDirectory(name, defaultDirectory string) string {
	if directory := o.componentTargetDirectories[name]; directory != "" {
		return directory
	}
	return defaultDirectory
}

func (o *options) GetComponentTargetDirectories() map[string]string {
	directories := make(map[string]string, len(o.componentTargetDirectories))
	for name, directory := range o.componentTargetDirectories {
		directories[name] = directory
	}
	return directories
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

// NewOptions returns a new Options instance for `glk generate base`.
//
// opts.TargetDirPath is treated as the on-disk root of the base repository being generated into.
// The component target directory is repoRoot/<base.target>.
// For landscape generation, NewLandscapeOptions overrides this with landscape-specific paths.
func NewOptions(opts *generateoptions.Options, fs afero.Afero) (Options, error) {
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
	directories := make(map[string]string)
	for _, component := range opts.Config.Components {
		if component.TargetDirectory != "" {
			directories[component.Name] = path.Clean(component.TargetDirectory)
		}
	}
	return &options{
		componentTargetDirectories: directories,
		componentVector:            componentVector,
		repoRoot:                   repoRoot,
		targetPath:                 targetPath,
		filesystem:                 fs,
		logger:                     opts.Log,
		mergeMode:                  *opts.Config.MergeMode,
	}
}

// overrideSource is one components.yaml override input for loadComponentVector.
type overrideSource struct {
	// path is the on-disk location of the override file.
	path string
}

// configuredOverrides resolves configured override paths against repoRoot.
// Returns sources marked as required-to-exist.
func configuredOverrides(paths []string, repoRoot string) []overrideSource {
	sources := make([]overrideSource, 0, len(paths))
	for _, p := range paths {
		sources = append(sources, overrideSource{path: path.Join(repoRoot, p)})
	}
	return sources
}

// loadComponentVector reads zero or more components.yaml override files (later sources override earlier ones) on top of the default component vector embedded in the binary.
// Sources marked requireExists return an error when missing; others are silently skipped.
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
		return nil, fmt.Errorf("failed to read local components.yaml file: %w", err)
	}
	if len(customBytes) == 0 {
		return nil, nil
	}

	obj := &utilscomponentvector.Components{}
	if err := yaml.Unmarshal(customBytes, obj); err != nil {
		return nil, fmt.Errorf("failed to parse local components.yaml file: %w", err)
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
	Options

	landscape  *configv1alpha1.LandscapeRepositoryConfig
	baseTarget string
}

// GetLandscapeURL returns the URL of the landscape git repository.
func (l *landscapeOptions) GetLandscapeURL() string {
	return l.landscape.URL
}

// GetLandscapeRef returns the git reference of the landscape repository.
func (l *landscapeOptions) GetLandscapeRef() configv1alpha1.SourceRef {
	return l.landscape.Ref
}

// GetRelativeBasePath returns the landscape-side path to the base content, i.e. landscape.baseLink joined with base.target.
func (l *landscapeOptions) GetRelativeBasePath() string {
	return path.Join(l.landscape.BaseLink, l.baseTarget)
}

// GetRelativeLandscapePath returns landscape.target
// This is the landscape directory within the landscape repository.
func (l *landscapeOptions) GetRelativeLandscapePath() string {
	return l.landscape.Target
}

// GetSourceKind returns the kind of Flux artifact source (GitRepository, OCIRepository).
func (l *landscapeOptions) GetSourceKind() configv1alpha1.SourceKind {
	if l.landscape.Kind == "" {
		return configv1alpha1.KindGitRepository
	}
	return l.landscape.Kind
}

// GetRelativeBaseComponentPath returns the path from a landscape component
// directory to the corresponding base component directory, suitable for kustomize "resources:" entries.
// Both endpoints are relative to the landscape repository root:
// the landscape side at landscape.target/<dir>,
// the base side at path.Join(landscape.baseLink, base.target)/<dir>.
func (l *landscapeOptions) GetRelativeBaseComponentPath(componentDir string) string {
	// The leading "/" provides a guaranteed common anchor to filepath.Rel, which makes both inputs absolute paths.
	from := path.Join("/", l.landscape.Target, componentDir)
	to := path.Join("/", l.landscape.BaseLink, l.baseTarget, componentDir)
	rel, err := filepath.Rel(from, to)
	if err != nil {
		// from/to are both absolute and well-formed; this should never error.
		return path.Join(l.landscape.BaseLink, l.baseTarget, componentDir)
	}
	return rel
}

// NewLandscapeOptions returns a new LandscapeOptions instance.
//
// opts.TargetDirPath is the on-disk root of the landscape repository.
// Both the base and the landscape components files are read from inside this repository, as specified in the configuration:
// the former at path.Join(landscape.baseLink, base.target) (where the base content is mounted), the latter at landscape.target.
// The landscape override is applied last so it takes precedence.
func NewLandscapeOptions(opts *generateoptions.Options, fs afero.Afero) (LandscapeOptions, error) {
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
		Options:    newOptions(opts, fs, repoRoot, path.Join(repoRoot, landscape.Target), componentVector),
		landscape:  landscape,
		baseTarget: base.Target,
	}, nil
}
