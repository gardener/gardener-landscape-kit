// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/elliotchance/orderedmap/v3"
	"github.com/go-logr/logr"

	"github.com/gardener/gardener-landscape-kit/pkg/components"
	"github.com/gardener/gardener-landscape-kit/pkg/migration"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/componentvector"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/files"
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
	// GenerateBase generates the base component.
	GenerateBase(components.Options) error
	// GenerateLandscape generates the landscape component.
	GenerateLandscape(components.LandscapeOptions) error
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
	r.components.Set(component.GetComponentMetadata().Name, component)
	return r.context.AddComponentContext(log, component.GetComponentMetadata(), r.currentComponentVector, r.nextComponentVector)
}

// GenerateBase generates the base component.
func (r *registry) GenerateBase(opts components.Options) error {
	prepared, err := r.migrationRunner.Prepare(opts)
	if err != nil {
		return fmt.Errorf("failed to prepare migrations: %w", err)
	}

	for _, component := range r.components.AllFromFront() {
		name := component.GetComponentMetadata().Name
		if err := component.GenerateBase(r.context, opts); err != nil {
			return err
		}
		if err := prepared.RunMigrateBase(name, r.context, opts); err != nil {
			return err
		}
	}

	return r.findAndRenderCustomComponents(opts)
}

// GenerateLandscape generates the landscape component.
func (r *registry) GenerateLandscape(opts components.LandscapeOptions) error {
	prepared, err := r.migrationRunner.Prepare(opts)
	if err != nil {
		return fmt.Errorf("failed to prepare migrations: %w", err)
	}

	for _, component := range r.components.AllFromFront() {
		name := component.GetComponentMetadata().Name
		if err := component.GenerateLandscape(r.context, opts); err != nil {
			return err
		}
		if err := prepared.RunMigrateLandscape(name, r.context, opts); err != nil {
			return err
		}
	}

	return r.findAndRenderCustomComponents(opts)
}

func (r *registry) findAndRenderCustomComponents(opts components.Options) error {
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

func (r *registry) renderCustomComponents(ocmComponentName, componentDir string, opts components.Options) error {
	relativeComponentDir, err := filepath.Rel(opts.GetTargetPath(), componentDir)
	if err != nil {
		return fmt.Errorf("error resolving custom component directory: %w", err)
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
