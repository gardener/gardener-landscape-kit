// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package landscape

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/afero"
	"github.com/spf13/cobra"

	"github.com/gardener/gardener-landscape-kit/componentvector"
	"github.com/gardener/gardener-landscape-kit/pkg/cmd"
	"github.com/gardener/gardener-landscape-kit/pkg/cmd/generate/options"
	"github.com/gardener/gardener-landscape-kit/pkg/components"
	"github.com/gardener/gardener-landscape-kit/pkg/registry"
	utilscomponentvector "github.com/gardener/gardener-landscape-kit/pkg/utils/componentvector"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/kustomization"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/version"
)

// NewCommand creates a new cobra.Command for running gardener-landscape-kit generate landscape.
func NewCommand(globalOpts *cmd.Options) *cobra.Command {
	opts := &options.Options{Options: globalOpts}

	cmd := &cobra.Command{
		Use:     "landscape (-c CONFIG_FILE) LANDSCAPE_REPO_ROOT",
		Short:   "Generate or update landscape specific directories",
		Example: "gardener-landscape-kit generate landscape -c ./example/20-componentconfig-glk.yaml ./",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := opts.Complete(args); err != nil {
				return err
			}

			options.WarnIfTargetNotRepoRoot(opts.TargetDirPath, afero.Afero{Fs: afero.NewOsFs()}, opts.Log)

			// general config validation
			if err := opts.Validate(); err != nil {
				return err
			}
			// specific validation for landscape generation
			if err := validate(opts); err != nil {
				return err
			}

			return run(cmd.Context(), opts)
		},
	}

	opts.AddFlags(cmd.Flags())

	return cmd
}

func validate(opts *options.Options) error {
	if opts.Config.Repositories.Landscape == nil {
		return fmt.Errorf("repositories.landscape config is required")
	}
	if opts.Config.Repositories.Base == nil {
		return fmt.Errorf("repositories.base config is required for landscape generation")
	}
	if strings.TrimSpace(opts.Config.Repositories.Base.Target) == "" {
		return fmt.Errorf("repositories.base.target must be set for landscape generation")
	}

	landscape := opts.Config.Repositories.Landscape

	// opts.TargetDirPath is the on-disk landscape repository root.
	// landscape.BaseLink is the mount point of the base repository root inside the landscape repo;
	// base.target is joined to reach the actual base content.
	pathToBase := filepath.Join(opts.TargetDirPath, landscape.BaseLink, opts.Config.Repositories.Base.Target)

	fs := afero.Afero{Fs: afero.NewOsFs()}
	baseDirExist, err := fs.DirExists(pathToBase)
	if err != nil {
		return fmt.Errorf("failed to check if base directory exists: %w", err)
	}
	if !baseDirExist {
		return fmt.Errorf("base directory does not exist at %q. Please generate the base or adjust the base paths in the gardener-landscape-kit config", pathToBase)
	}
	if err := version.ValidateLandscapeVersionCompatibility(pathToBase, fs); err != nil {
		return fmt.Errorf("version compatibility check failed: %w", err)
	}

	return nil
}

func run(_ context.Context, opts *options.Options) error {
	fs := afero.Afero{Fs: afero.NewOsFs()}
	componentOpts, err := components.NewRepositoryLandscapeOptions(opts, fs)
	if err != nil {
		return fmt.Errorf("failed to create component options: %w", err)
	}

	currentComponentVector, err := utilscomponentvector.ReadComponentVectorMetadata(opts.TargetDirPath, fs)
	if err != nil {
		return fmt.Errorf("failed to read current component vector metadata: %w", err)
	}

	componentsVector, err := componentOpts.GetComponentsVector("")
	if err != nil {
		return err
	}

	reg, err := registry.New(currentComponentVector, componentsVector, registry.MigrationRegistrations)
	if err != nil {
		return fmt.Errorf("failed to initialise migration runner: %w", err)
	}
	if err := registry.RegisterAllComponents(opts.Log, reg, opts.Config); err != nil {
		return fmt.Errorf("failed to register components: %w", err)
	}

	componentVersion, _ := componentsVector.FindComponentVersion(componentvector.NameGardenerGardenerLandscapeKit)
	if err := version.CheckGLKComponentVersion(componentVersion, opts.Config, opts.Log); err != nil {
		return fmt.Errorf("version validation failed: %w", err)
	}

	if err := reg.GenerateLandscape(componentOpts); err != nil {
		return fmt.Errorf("failed to generate landscape components: %w", err)
	}

	if err := utilscomponentvector.WriteComponentVectorMetadata(componentsVector, componentOpts.GetTargetPath(), fs); err != nil {
		return fmt.Errorf("failed to write component vector metadata: %w", err)
	}

	return kustomization.WriteLandscapeComponentsKustomizations(componentOpts)
}
