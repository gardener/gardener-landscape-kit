// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package registry

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/elliotchance/orderedmap/v3"
	"github.com/go-logr/logr"

	configv1alpha1 "github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	"github.com/gardener/gardener-landscape-kit/pkg/components"
	"github.com/gardener/gardener-landscape-kit/pkg/migration"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/componentvector"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/files"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/kustomization"
)

const (
	// CustomComponentNameFilename is the filename containing a custom OCM component name.
	CustomComponentNameFilename = "component-name"
	// TemplateSuffix is the file extension used to identify custom component template files.
	TemplateSuffix = ".tpl"
)

// Interface is the interface for a component registry.
type Interface interface {
	// RegisterComponent registers a component in the registry.
	RegisterComponent(logr.Logger, components.Interface) error
	// GenerateBase generates registered components in the base repository.
	GenerateBase(components.RepositoryOptions) error
	// GenerateLandscape generates registered components in the landscape repository.
	GenerateLandscape(components.RepositoryLandscapeOptions) error
}

type registry struct {
	context                *components.ComponentsContext
	currentComponentVector componentvector.Interface
	nextComponentVector    componentvector.Interface
	components             *orderedmap.OrderedMap[string, components.Interface]
	migrationRunner        *migration.Runner
}

// RegisterComponent registers a component in the registry.
func (r *registry) RegisterComponent(log logr.Logger, component components.Interface) error {
	metadata := component.GetComponentMetadata()
	if err := r.context.AddComponentContext(log, metadata, r.currentComponentVector, r.nextComponentVector); err != nil {
		return err
	}
	r.components.Set(metadata.Name, component)
	return nil
}

// GenerateBase generates registered components in the base repository.
func (r *registry) GenerateBase(opts components.RepositoryOptions) error {
	if err := r.validateComponentVersions(opts); err != nil {
		return err
	}
	paths, err := r.resolvePaths(opts)
	if err != nil {
		return err
	}
	prepared, err := r.migrationRunner.Prepare(opts)
	if err != nil {
		return fmt.Errorf("failed to prepare migrations: %w", err)
	}

	for name, component := range r.components.AllFromFront() {
		componentOpts := components.NewOptions(opts, paths[name])
		if err := component.GenerateBase(r.context, componentOpts); err != nil {
			return fmt.Errorf("generate base for component %q: %w", name, err)
		}
		if err := prepared.RunMigrateBase(name, r.context, componentOpts); err != nil {
			return err
		}
	}

	return r.findAndRenderCustomComponents(opts)
}

// GenerateLandscape generates registered components in the landscape repository.
func (r *registry) GenerateLandscape(opts components.RepositoryLandscapeOptions) error {
	if err := r.validateComponentVersions(opts); err != nil {
		return err
	}
	paths, err := r.resolvePaths(opts)
	if err != nil {
		return err
	}
	_, fluxEnabled := paths["flux"]
	if err := kustomization.ValidateLandscapeDiscovery(opts, fluxEnabled); err != nil {
		return err
	}
	prepared, err := r.migrationRunner.Prepare(opts)
	if err != nil {
		return fmt.Errorf("failed to prepare migrations: %w", err)
	}

	for name, component := range r.components.AllFromFront() {
		componentOpts := components.NewLandscapeOptions(opts, paths[name])
		if err := component.GenerateLandscape(r.context, componentOpts); err != nil {
			return fmt.Errorf("generate landscape for component %q: %w", name, err)
		}
		if err := prepared.RunMigrateLandscape(name, r.context, componentOpts); err != nil {
			return err
		}
	}

	if err := r.findAndRenderCustomComponents(opts); err != nil {
		return err
	}
	return kustomization.WriteLandscapeComponentsKustomizations(opts, fluxEnabled)
}

func (r *registry) validateComponentVersions(opts components.RepositoryOptions) error {
	var errs []error
	for name, component := range r.components.AllFromFront() {
		ref := component.GetComponentMetadata().ComponentRef
		if ref == nil {
			continue
		}
		var version string
		if r.nextComponentVector != nil {
			version, _ = r.nextComponentVector.FindComponentVersion(ref.Name)
		}
		if err := ref.ValidateVersion(version); err != nil {
			err = fmt.Errorf("component %q (componentRef %q): %w", name, ref.Name, err)
			if opts.GetVersionCheckMode() == configv1alpha1.VersionCheckModeWarning {
				opts.GetLogger().Info("Component version check failed", "warning", err.Error())
			} else {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (r *registry) resolvePaths(opts components.RepositoryOptions) (map[string]components.ComponentPaths, error) {
	for _, output := range []string{opts.GetTargetPath(), filepath.Join(opts.GetTargetPath(), files.GLKSystemDirName)} {
		if err := files.ValidateWritePath(opts.GetFilesystem(), opts.GetRepoRoot(), output); err != nil {
			return nil, err
		}
	}
	paths := make(map[string]components.ComponentPaths, r.components.Len())
	outputPaths := make(map[string]string, r.components.Len())
	for name, component := range r.components.AllFromFront() {
		resolved, err := components.ResolveComponentPaths(opts, component.GetComponentMetadata())
		if err != nil {
			return nil, fmt.Errorf("resolve paths for component %q: %w", name, err)
		}
		paths[name] = resolved
		for _, output := range []string{
			filepath.Join(resolved.OutputRoot, resolved.Directory),
			filepath.Join(resolved.OutputRoot, files.GLKSystemDirName, files.DefaultDirName, resolved.Directory),
		} {
			if err := files.ValidateWritePath(opts.GetFilesystem(), opts.GetRepoRoot(), output); err != nil {
				return nil, fmt.Errorf("validate output for component %q: %w", name, err)
			}
		}
		if resolved.Directory != "" {
			outputPaths[name] = resolved.RepositoryPath
		}
	}
	// Also validate the actual generation targets, including components registered directly.
	var discoveryRoot string
	if _, fluxEnabled := paths["flux"]; fluxEnabled {
		target, err := filepath.Rel(opts.GetRepoRoot(), opts.GetTargetPath())
		if err != nil {
			return nil, err
		}
		discoveryRoot = path.Join(filepath.ToSlash(target), components.DirName)
	}
	if err := validateOutputPaths(outputPaths, discoveryRoot); err != nil {
		return nil, err
	}
	return paths, nil
}

func (r *registry) findAndRenderCustomComponents(opts components.RepositoryOptions) error {
	return opts.GetFilesystem().Walk(opts.GetTargetPath(), func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || info.Name() != CustomComponentNameFilename {
			return nil
		}

		content, err := opts.GetFilesystem().ReadFile(path)
		if err != nil {
			return err
		}
		name := strings.TrimSpace(string(content))
		opts.GetLogger().Info("Found custom component", "name", name, "file", path)

		return r.renderCustomComponents(name, filepath.Dir(path), opts)
	})
}

func (r *registry) renderCustomComponents(ocmComponentName, componentDir string, opts components.RepositoryOptions) error {
	relativeComponentDir, err := filepath.Rel(opts.GetTargetPath(), componentDir)
	if err != nil {
		return fmt.Errorf("error resolving custom component directory %q: %w", componentDir, err)
	}
	componentVector, err := opts.GetComponentsVector(relativeComponentDir)
	if err != nil {
		return fmt.Errorf("error getting components vector: %w", err)
	}
	cv := componentVector.FindComponentVector(ocmComponentName)
	if cv == nil {
		return fmt.Errorf("no component vector found for custom component %s", ocmComponentName)
	}

	return opts.GetFilesystem().Walk(componentDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(info.Name(), TemplateSuffix) {
			return nil
		}
		content, err := opts.GetFilesystem().ReadFile(path)
		if err != nil {
			return err
		}
		values, err := cv.TemplateValues()
		if err != nil {
			return fmt.Errorf("error getting template values for custom component %s: %w", ocmComponentName, err)
		}
		renderedContent, _, err := files.RenderTemplate(content, info.Name(), values)
		if err != nil {
			return fmt.Errorf("error rendering template file %s for custom component %s: %w", path, ocmComponentName, err)
		}
		targetFile := strings.TrimSuffix(path, TemplateSuffix)
		if err := opts.GetFilesystem().WriteFile(targetFile, renderedContent, 0600); err != nil {
			return fmt.Errorf("error writing rendered template file %s for custom component %s: %w", targetFile, ocmComponentName, err)
		}
		opts.GetLogger().Info("Rendered custom component template file", "component", ocmComponentName, "templateFile", path, "outputFile", targetFile)
		return nil
	})
}

// New creates a new component registry.
func New(current, next componentvector.Interface, registrations []migration.Registration) (Interface, error) {
	runner, err := migration.NewRunner(registrations)
	if err != nil {
		return nil, err
	}
	return &registry{
		context:                components.NewContext(),
		currentComponentVector: current,
		nextComponentVector:    next,
		components:             orderedmap.NewOrderedMap[string, components.Interface](),
		migrationRunner:        runner,
	}, nil
}
