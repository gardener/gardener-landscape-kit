// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package registry

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/elliotchance/orderedmap/v3"
	"github.com/go-logr/logr"
	"k8s.io/apimachinery/pkg/util/sets"

	"github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	"github.com/gardener/gardener-landscape-kit/pkg/components"
	"github.com/gardener/gardener-landscape-kit/pkg/components/flux"
	calico "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/networking-calico"
	cilium "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/networking-cilium"
	gardenlinux "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/os-gardenlinux"
	suse "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/os-suse-chost"
	alicloud "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/provider-alicloud"
	aws "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/provider-aws"
	azure "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/provider-azure"
	gcp "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/provider-gcp"
	openstack "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/provider-openstack"
	gvisor "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/runtime-gvisor"
	certservice "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/shoot-cert-service"
	dnsservice "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/shoot-dns-service"
	networkingproblemdetector "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/shoot-networking-problemdetector"
	oidcservice "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/shoot-oidc-service"
	traefik "github.com/gardener/gardener-landscape-kit/pkg/components/gardener-extensions/shoot-traefik"
	"github.com/gardener/gardener-landscape-kit/pkg/components/gardener/garden"
	"github.com/gardener/gardener-landscape-kit/pkg/components/gardener/operator"
	virtualgardenaccess "github.com/gardener/gardener-landscape-kit/pkg/components/gardener/virtual-garden-access"
	githubcomponent "github.com/gardener/gardener-landscape-kit/pkg/components/github"
	gardenconfig "github.com/gardener/gardener-landscape-kit/pkg/components/virtual-garden/garden-config"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/files"
)

// ComponentList contains all available components.
var ComponentList = []func() (components.Interface, error){
	flux.NewComponent,
	githubcomponent.NewComponent,
	operator.NewComponent,
	garden.NewComponent,
	calico.NewComponent,
	cilium.NewComponent,
	alicloud.NewComponent,
	aws.NewComponent,
	azure.NewComponent,
	gcp.NewComponent,
	openstack.NewComponent,
	gardenlinux.NewComponent,
	suse.NewComponent,
	certservice.NewComponent,
	dnsservice.NewComponent,
	oidcservice.NewComponent,
	traefik.NewComponent,
	networkingproblemdetector.NewComponent,
	gvisor.NewComponent,
	virtualgardenaccess.NewComponent,
	gardenconfig.NewComponent,
}

// RegisterAllComponents validates output directories and registers only enabled components.
func RegisterAllComponents(log logr.Logger, registry Interface, config *v1alpha1.LandscapeKitConfiguration) error {
	orderedComponents := orderedmap.NewOrderedMap[string, components.Interface]()
	for _, newComponent := range ComponentList {
		component, err := newComponent()
		if err != nil {
			return fmt.Errorf("failed to create component: %w", err)
		}
		orderedComponents.Set(component.GetComponentMetadata().Name, component)
	}

	if err := selectComponents(config, orderedComponents); err != nil {
		return err
	}
	directories := make(map[string]string)
	if config != nil {
		for _, entry := range config.Components {
			component, _ := orderedComponents.Get(entry.Name)
			metadata := component.GetComponentMetadata()
			directory := metadata.Directory
			if entry.TargetDirectory != "" {
				if !strings.HasPrefix(directory, components.ComponentsRootPrefix) {
					return fmt.Errorf("target directory overrides are not supported for component %s", entry.Name)
				}
				if err := files.ValidateRelativeDirectory(entry.TargetDirectory, true); err != nil {
					return fmt.Errorf("invalid target directory for component %q: %w", entry.Name, err)
				}
				directory = components.ComponentsRootPrefix + entry.TargetDirectory
			}
			if strings.HasPrefix(directory, components.ComponentsRootPrefix) {
				directories[entry.Name] = strings.TrimPrefix(directory, components.ComponentsRootPrefix)
			}
			metadata.Directory = directory
		}
		if err := validateOutputPaths(directories, ""); err != nil {
			return err
		}
	}

	for _, component := range orderedComponents.AllFromFront() {
		if err := registry.RegisterComponent(log, component); err != nil {
			return fmt.Errorf("failed to register component: %w", err)
		}
	}

	return nil
}

// validateOutputPaths checks resolved repository-relative paths, independently of component types.
func validateOutputPaths(paths map[string]string, discoveryRoot string) error {
	names := slices.Sorted(maps.Keys(paths))
	discoveryRoot = strings.ToLower(discoveryRoot)
	for i, name := range names {
		directory := strings.ToLower(paths[name])
		if discoveryRoot != "" && directory == discoveryRoot {
			return fmt.Errorf("component %q output directory %q is reserved for Flux component discovery", name, paths[name])
		}
		for _, otherName := range names[:i] {
			other := strings.ToLower(paths[otherName])
			if directory == other || directory == "." || other == "." || strings.HasPrefix(directory, other+"/") || strings.HasPrefix(other, directory+"/") {
				return fmt.Errorf("components %q and %q have conflicting target directories %q and %q", otherName, name, paths[otherName], paths[name])
			}
		}
	}
	return nil
}

func selectComponents(config *v1alpha1.LandscapeKitConfiguration, orderedComponents *orderedmap.OrderedMap[string, components.Interface]) error {
	// An omitted or empty `components` list enables no components: only explicitly listed components are registered.
	if config == nil || len(config.Components) == 0 {
		for _, name := range slices.Collect(orderedComponents.Keys()) {
			orderedComponents.Delete(name)
		}
		return nil
	}

	// Non-empty -> positive allow-list: validate names, then delete anything not listed.
	listedComponents := sets.New[string]()
	for _, comp := range config.Components {
		listedComponents.Insert(comp.Name)
	}

	availableComponents := slices.Collect(orderedComponents.Keys())
	invalidComponentNames := listedComponents.Difference(sets.New(availableComponents...))
	if len(invalidComponentNames) > 0 {
		return fmt.Errorf(
			"configuration contains invalid component names: %s - available component names are: %s",
			strings.Join(invalidComponentNames.UnsortedList(), ", "),
			strings.Join(availableComponents, ", "),
		)
	}

	for _, componentName := range availableComponents {
		if !listedComponents.Has(componentName) {
			orderedComponents.Delete(componentName)
		}
	}

	return nil
}
