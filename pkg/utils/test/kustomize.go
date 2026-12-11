// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package test

import (
	"fmt"
	"path/filepath"

	"github.com/go-logr/logr"
	"github.com/spf13/afero"
	"sigs.k8s.io/kustomize/api/krusty"
	kustomizetypes "sigs.k8s.io/kustomize/api/types"
	"sigs.k8s.io/kustomize/kyaml/filesys"

	"github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	"github.com/gardener/gardener-landscape-kit/pkg/cmd"
	generateoptions "github.com/gardener/gardener-landscape-kit/pkg/cmd/generate/options"
	"github.com/gardener/gardener-landscape-kit/pkg/components"
)

type filesystemAdapter struct {
	afero afero.Afero
}

var _ filesys.FileSystem = &filesystemAdapter{}

func (fsa filesystemAdapter) Create(path string) (filesys.File, error) {
	return fsa.afero.Create(path)
}

func (fsa filesystemAdapter) Mkdir(path string) error {
	return fsa.afero.Mkdir(path, 0755)
}

func (fsa filesystemAdapter) MkdirAll(path string) error {
	return fsa.afero.MkdirAll(path, 0755)
}

func (fsa filesystemAdapter) Open(path string) (filesys.File, error) {
	return fsa.afero.Open(path)
}

func (fsa filesystemAdapter) IsDir(path string) bool {
	b, err := fsa.afero.IsDir(path)
	return err == nil && b
}

func (fsa filesystemAdapter) ReadDir(path string) ([]string, error) {
	fileInfos, err := fsa.afero.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, fi := range fileInfos {
		names = append(names, fi.Name())
	}
	return names, nil
}

func (fsa filesystemAdapter) CleanedAbs(path string) (filesys.ConfirmedDir, string, error) {
	path = filepath.Clean(path)
	if fsa.IsDir(path) {
		return filesys.ConfirmedDir(path), "", nil
	}
	return filesys.ConfirmedDir(filepath.Dir(path)), filepath.Base(path), nil
}

func (fsa filesystemAdapter) Exists(path string) bool {
	b, err := fsa.afero.Exists(path)
	return err == nil && b
}

func (fsa filesystemAdapter) Glob(_ string) ([]string, error) {
	return nil, fmt.Errorf("not implemented")
}

func (fsa filesystemAdapter) RemoveAll(path string) error {
	return fsa.afero.RemoveAll(path)
}

func (fsa filesystemAdapter) ReadFile(path string) ([]byte, error) {
	// MemMapFs allows reading directories as empty files. Match an on-disk filesystem
	// so Kustomize recognizes directory resources and loads their Kustomizations.
	if fsa.IsDir(path) {
		return nil, fmt.Errorf("cannot read directory %q as a file", path)
	}
	return fsa.afero.ReadFile(path)
}

func (fsa filesystemAdapter) Walk(path string, walkFn filepath.WalkFunc) error {
	return fsa.afero.Walk(path, walkFn)
}

func (fsa filesystemAdapter) WriteFile(path string, data []byte) error {
	return fsa.afero.WriteFile(path, data, 0644)
}

// KustomizeDir runs kustomize build on the given path using the provided afero filesystem
func KustomizeDir(fs afero.Afero, path string) ([]byte, error) {
	return kustomizeDir(fs, path, kustomizetypes.LoadRestrictionsRootOnly)
}

// KustomizeFluxDir uses Flux's load restrictions: references may leave spec.path within the source artifact.
func KustomizeFluxDir(fs afero.Afero, path string) ([]byte, error) {
	return kustomizeDir(fs, path, kustomizetypes.LoadRestrictionsNone)
}

func kustomizeDir(fs afero.Afero, path string, restrictions kustomizetypes.LoadRestrictions) ([]byte, error) {
	fSys := &filesystemAdapter{afero: fs}
	opts := krusty.MakeDefaultOptions()
	opts.LoadRestrictions = restrictions
	k := krusty.MakeKustomizer(opts)
	resMap, err := k.Run(fSys, path)
	if err != nil {
		return nil, err
	}
	return resMap.AsYaml()
}

// KustomizeComponent generates the base and landscape for the given component and runs kustomize build on the given component path.
func KustomizeComponent(
	fs afero.Afero,
	component components.Interface,
	relativeComponentPath string,
	cfgFn ...func(*v1alpha1.LandscapeKitConfiguration),
) ([]byte, error) {
	// Both repos share an on-disk root "/repo". The landscape repo's root is /repo (TargetDirPath for landscape gen),
	// and its content lives at landscape.Target = "./landscapeDir".
	// The base repo's root maps to /repo/baseDir on disk (TargetDirPath for base gen with base.Target = "./").
	// landscape.BaseLink = "./baseDir" is the base repository root mount point inside the landscape repo.
	// base.Target = "./" means the base content is at the repo root, so baseLink + base.target = "./baseDir".
	cfg := &v1alpha1.LandscapeKitConfiguration{
		Repositories: &v1alpha1.RepositoriesConfig{
			Base: &v1alpha1.BaseRepositoryConfig{
				Target: "./",
			},
			Landscape: &v1alpha1.LandscapeRepositoryConfig{
				BaseLink: "./baseDir",
				Target:   "./landscapeDir",
			},
		},
	}
	for _, fn := range cfgFn {
		fn(cfg)
	}
	v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(cfg)

	cmdOpts := &cmd.Options{Log: logr.Discard()}
	baseGenOpts := &generateoptions.Options{
		TargetDirPath: "/repo/baseDir",
		Options:       cmdOpts,
		Config:        cfg,
	}
	baseOpts, err := components.NewOptions(baseGenOpts, fs)
	if err != nil {
		return nil, fmt.Errorf("failed to create base options: %w", err)
	}
	directory := components.ResolveComponentDirectory(component.GetComponentMetadata(), "")
	basePaths, err := components.ResolveComponentPaths(baseOpts, directory)
	if err != nil {
		return nil, err
	}
	if err := component.GenerateBase(components.NewContext(), components.WithComponentOptions(baseOpts, basePaths)); err != nil {
		return nil, fmt.Errorf("failed to generate component base: %w", err)
	}

	landscapeGenOpts := &generateoptions.Options{
		TargetDirPath: "/repo",
		Options:       cmdOpts,
		Config:        cfg,
	}
	landscapeOpts, err := components.NewLandscapeOptions(landscapeGenOpts, fs)
	if err != nil {
		return nil, fmt.Errorf("failed to create landscape options: %w", err)
	}
	landscapePaths, err := components.ResolveComponentPaths(landscapeOpts, directory)
	if err != nil {
		return nil, err
	}
	if err := component.GenerateLandscape(components.NewContext(), components.WithComponentLandscapeOptions(landscapeOpts, landscapePaths)); err != nil {
		return nil, fmt.Errorf("failed to generate component landscape: %w", err)
	}

	return KustomizeDir(fs, filepath.Join("/repo/landscapeDir", relativeComponentPath))
}
