// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package components

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/gardener/gardener/pkg/utils/imagevector"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/utils/ptr"
	descriptorruntime "ocm.software/open-component-model/bindings/go/descriptor/runtime"
	descriptorv2 "ocm.software/open-component-model/bindings/go/descriptor/v2"
	accessv1 "ocm.software/open-component-model/bindings/go/oci/spec/access/v1"

	"github.com/gardener/gardener-landscape-kit/componentvector"
	"github.com/gardener/gardener-landscape-kit/pkg/ocm/components/helpers"
	ocmimagevector "github.com/gardener/gardener-landscape-kit/pkg/ocm/imagevector"
	"github.com/gardener/gardener-landscape-kit/pkg/ocm/ociaccess"
	utilscomponentvector "github.com/gardener/gardener-landscape-kit/pkg/utils/componentvector"
)

// ComponentReference is a reference to a component in the format "name:version".
type ComponentReference string

const (
	rootComponentReference = "<ROOT>"
	// ResourceTypeOCIImage is a resource type for OCI images.
	ResourceTypeOCIImage = "ociImage"
	// ResourceTypeHelmChart is a resource type for helm charts.
	ResourceTypeHelmChart = "helmChart/v1"
	// ResourceTypeHelmChartImageMap is a resource type for helm chart image maps.
	ResourceTypeHelmChartImageMap = "helmchart-imagemap"
)

// ComponentReferenceFromNameAndVersion creates a ComponentReference from name and version.
func ComponentReferenceFromNameAndVersion(name, version string) ComponentReference {
	return ComponentReference(fmt.Sprintf("%s:%s", name, version))
}

// Dependency represents a dependency of a component, including its image vector.
type Dependency struct {
	ComponentReference

	LocalName string

	ImageVector []ocmimagevector.ExtendedImageSource
}

// Components manages a collection of components, their dependencies, and associated image vectors.
type Components struct {
	lock         sync.Mutex
	dependents   map[ComponentReference]sets.Set[ComponentReference]
	dependencies map[ComponentReference][]Dependency
	mappedImages map[ComponentReference][]*ocmimagevector.ExtendedImageSource
	resources    map[ComponentReference][]Resource

	kubernetesComponent *ComponentReference
}

// Resource represents a resource associated with a component.
type Resource struct {
	// Name is the name of the resource.
	Name string `json:"name"`
	// Alias is an optional alias name of the resource.
	Alias *string `json:"alias,omitempty"`
	// Version is the version of the resource.
	Version string `json:"version"`
	// Type is the type of the resource (e.g., "ociImage", "helmChart/v1").
	Type string `json:"type"`
	// Value is the reference or URL of the resource (for types like "ociImage", "helmChart/v1")
	// or other relevant information depending on the resource type.
	Value string `json:"value"`
	// Local optionally indicates whether the resource is a local OCI image of the component and not an external reference.
	// Only relevant for resources of type "ociImage".
	Local *bool `json:"local,omitempty"`
}

// ResourcesOutput is the output format for the resources JSON output.
type ResourcesOutput struct {
	Resources []Resource `json:"resources"`
}

// NewComponents creates a new instance of Components.
func NewComponents() *Components {
	return &Components{
		dependents:   make(map[ComponentReference]sets.Set[ComponentReference]),
		dependencies: make(map[ComponentReference][]Dependency),
		mappedImages: make(map[ComponentReference][]*ocmimagevector.ExtendedImageSource),
		resources:    make(map[ComponentReference][]Resource),
	}
}

func (c *Components) addComponent(result *ociaccess.FindComponentVersionResult) error {
	c.lock.Lock()
	defer c.lock.Unlock()

	cref := descriptorToComponentReference(result.Descriptor)
	imageVector, err := c.extractImageVectorFromResources(result)
	if err != nil {
		return fmt.Errorf("could not extract image vector from descriptor: %s", err)
	}
	// resources are added as dependency to itself.
	c.dependencies[cref] = append(c.dependencies[cref], Dependency{
		ComponentReference: cref,
		ImageVector:        imageVector,
	})

	resources, err := c.extractResourcesFromDescriptor(result)
	if err != nil {
		return fmt.Errorf("could not extract resources from descriptor: %s", err)
	}
	c.resources[cref] = resources

	for _, label := range result.Descriptor.Component.Labels {
		switch label.Name {
		case LabelImageVectorImages:
			images, err := rawToImageSources(label.Value)
			if err != nil {
				return fmt.Errorf("could not extract image vector from label value: %s", err)
			}
			if len(images) > 0 {
				c.mappedImages[cref] = images
			}
		case LabelImageVectorApplication:
			labelValue, err := toString(label.Value)
			if err != nil {
				return fmt.Errorf("unexpected value for label %q in component %s: %w", label.Name, cref, err)
			}
			if labelValue == LabelImageVectorApplicationValueKubernetes {
				if c.kubernetesComponent != nil {
					return fmt.Errorf("non-unique kubernetes component: [%s,%s]", *c.kubernetesComponent, cref)
				}
				c.kubernetesComponent = &cref
			}
		}
	}

	if _, exists := c.dependents[cref]; exists {
		return nil
	}

	c.dependents[cref] = sets.New[ComponentReference](rootComponentReference)
	c.dependencies[rootComponentReference] = append(c.dependencies[rootComponentReference], Dependency{ComponentReference: cref})

	return nil
}

func (c *Components) extractImageVectorFromResources(result *ociaccess.FindComponentVersionResult) ([]ocmimagevector.ExtendedImageSource, error) {
	var vector []ocmimagevector.ExtendedImageSource
	for _, res := range result.Descriptor.Component.Resources {
		src, err := resourceToImageSource(res, result.RepositoryHost)
		if err != nil {
			return nil, fmt.Errorf("failed to convert resource %s to image source: %w", res.Name, err)
		}
		if src != nil {
			vector = append(vector, *src)
		}
	}
	return vector, nil
}

func (c *Components) extractResourcesFromDescriptor(result *ociaccess.FindComponentVersionResult) ([]Resource, error) {
	var resources []Resource
	for _, res := range result.Descriptor.Component.Resources {
		switch res.Type {
		case ResourceTypeOCIImage:
			src, err := resourceToImageSource(res, result.RepositoryHost)
			if err != nil {
				return nil, fmt.Errorf("failed to convert resource %s to image source: %w", res.Name, err)
			}
			if src != nil {
				var reference string
				if src.Ref != nil {
					reference = *src.Ref
				} else if src.Repository != nil && src.Tag != nil {
					reference = fmt.Sprintf("%s:%s", *src.Repository, *src.Tag)
				}

				if reference == "" {
					return nil, fmt.Errorf("could not determine reference for resource %s", res.Name)
				}
				resource := Resource{
					Name:    src.Name,
					Version: res.Version,
					Type:    res.Type,
					Value:   reference,
				}
				if src.Local {
					resource.Local = new(true)
				}
				if src.ResourceName != src.Name && src.ResourceName != "" {
					resource.Alias = new(src.ResourceName)
				}
				resources = append(resources, resource)
			}
		case ResourceTypeHelmChart:
			imageReference, err := extractImageReference(res, result.RepositoryHost)
			if err != nil {
				return nil, err
			}
			resources = append(resources, Resource{
				Name:    res.Name,
				Version: res.Version,
				Type:    res.Type,
				Value:   imageReference,
			})
		case ResourceTypeHelmChartImageMap:
			var localBlob descriptorv2.LocalBlob
			if err := ociaccess.DefaultScheme.Convert(res.Access, &localBlob); err != nil {
				return nil, err
			}
			blob := result.LocalBlobs[ociaccess.NameVersionType{
				Name:    res.Name,
				Version: res.Version,
				Type:    res.Type,
			}]
			if blob == nil {
				return nil, fmt.Errorf("could not find local blob for resource %s:%s of type %s", res.Name, res.Version, res.Type)
			}
			resources = append(resources, Resource{
				Name:    res.Name,
				Version: res.Version,
				Type:    res.Type,
				Value:   string(blob),
			})
		}
	}

	return resources, nil
}

// AddComponentDependency adds a component and its dependency.
// It returns true if the dependency was newly added.
func (c *Components) AddComponentDependency(component ComponentReference, dependency Dependency) bool {
	c.lock.Lock()
	defer c.lock.Unlock()

	if component == dependency.ComponentReference {
		return false // skip self-references
	}
	set, existing := c.dependents[dependency.ComponentReference]
	if !existing {
		set = sets.New(component)
		c.dependents[dependency.ComponentReference] = set
	} else {
		set.Insert(component)
	}
	c.dependencies[component] = append(c.dependencies[component], dependency)
	return !existing
}

// AddComponentDependencies adds a component and its dependencies from the given descriptor.
// It returns the newly added component references.
func (c *Components) AddComponentDependencies(result *ociaccess.FindComponentVersionResult) ([]ComponentReference, error) {
	if err := c.addComponent(result); err != nil {
		return nil, err
	}

	component := descriptorToComponentReference(result.Descriptor)
	dependencies := make(map[ComponentReference]*Dependency)
	for _, ref := range result.Descriptor.Component.References {
		cref, imageSource, err := referenceToComponentReferenceWithImageSource(ref)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve component reference %q: %w", ref, err)
		}
		dependency := dependencies[cref]
		if dependency == nil {
			dependency = &Dependency{
				ComponentReference: cref,
				LocalName:          ref.Name,
			}
			dependencies[cref] = dependency
		}
		if imageSource != nil {
			dependency.ImageVector = append(dependency.ImageVector, *imageSource)
		}
	}
	extraRefs, err := extraReferences(result.Descriptor)
	if err != nil {
		return nil, err
	}
	for _, ref := range extraRefs {
		cref := ComponentReference(fmt.Sprintf("%s:%s", ref.ComponentReference.Name, ref.ComponentReference.Version))
		dependency := dependencies[cref]
		if dependency == nil {
			dependency = &Dependency{
				ComponentReference: cref,
			}
			dependencies[cref] = dependency
		}
	}

	var newComponents []ComponentReference
	for cref, dep := range dependencies {
		if c.AddComponentDependency(component, *dep) {
			newComponents = append(newComponents, cref)
		}
	}

	return newComponents, nil
}

// GetSortedComponents returns all components sorted by their reference.
func (c *Components) GetSortedComponents() []ComponentReference {
	c.lock.Lock()
	defer c.lock.Unlock()

	var sorted []ComponentReference
	for cref := range c.dependents {
		sorted = append(sorted, cref)
	}
	slices.Sort(sorted)
	return sorted
}

// GetResources returns all resources associated with the given component reference.
func (c *Components) GetResources(cref ComponentReference) []Resource {
	c.lock.Lock()
	defer c.lock.Unlock()

	return c.resources[cref]
}

// DumpComponentRefListAsYAML dumps all components and their versions as a YAML string.
func (c *Components) DumpComponentRefListAsYAML() (string, error) {
	var (
		names []string
		m     = make(map[string][]string)
	)
	for _, cref := range c.GetSortedComponents() {
		name, version, err := cref.ExtractNameAndVersion()
		if err != nil {
			return "", err
		}
		if _, exists := m[name]; !exists {
			names = append(names, name)
		}
		m[name] = append(m[name], version)
	}

	var sb strings.Builder
	sb.WriteString("components:\n")
	for _, name := range names {
		sb.WriteString("- name: " + name + "\n")
		sb.WriteString("  versions: [" + strings.Join(m[name], ", ") + "]\n")
	}
	return sb.String(), nil
}

// GetGLKComponents returns the components as fetched from the OCM component descriptors.
func (c *Components) GetGLKComponents(customComponents sets.Set[string], ignoreMissing bool) (*utilscomponentvector.Components, error) {
	componentVectorBytes := componentvector.DefaultComponentsYAML
	defaultComponentVector, err := utilscomponentvector.NewWithOverride(componentVectorBytes, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create component vector: %w", err)
	}

	result := &utilscomponentvector.Components{}
	foundNames := sets.New[string]()
	versionsByName := map[string][]ComponentReference{}
	for _, cref := range c.GetSortedComponents() {
		ocmName, version, err := cref.ExtractNameAndVersion()
		if err != nil {
			return nil, fmt.Errorf("failed to extract name and version from component reference %s: %w", cref, err)
		}
		var cv *utilscomponentvector.ComponentVector
		if def := defaultComponentVector.FindComponentVector(ocmName); def != nil {
			cv = &utilscomponentvector.ComponentVector{
				Name:             ocmName,
				Version:          version,
				SourceRepository: def.SourceRepository,
			}
		} else if customComponents.Has(ocmName) {
			cv = &utilscomponentvector.ComponentVector{
				Name:    ocmName,
				Version: version,
			}
		}
		if cv != nil {
			versionsByName[ocmName] = append(versionsByName[ocmName], cref)
			result.Components = append(result.Components, cv)
			if err := c.addGLKComponentResources(cref, cv); err != nil {
				return nil, fmt.Errorf("could not add component resources for component %s: %w", cref, err)
			}
			if err := c.addGLKImageVectorOverwrite(cref, cv); err != nil {
				return nil, fmt.Errorf("could not add image vector overwrite for component %s: %w", cref, err)
			}
			if err := c.addGLKComponentsImageOverwrites(cref, cv); err != nil {
				return nil, fmt.Errorf("could not add components image overwrites for component %s: %w", cref, err)
			}
			foundNames.Insert(ocmName)
		}
	}

	if err := c.checkUniqueVersions(versionsByName); err != nil {
		return nil, err
	}

	if !ignoreMissing {
		missingNames := sets.New[string](defaultComponentVector.ComponentNames()...)
		missingNames.Insert(customComponents.UnsortedList()...)
		missingNames.Delete(foundNames.UnsortedList()...)
		if len(missingNames) > 0 {
			missing := missingNames.UnsortedList()
			sort.Strings(missing)
			return nil, fmt.Errorf("missing components in OCM descriptors: %s", strings.Join(missing, ", "))
		}
	}
	slices.SortFunc(result.Components, func(a, b *utilscomponentvector.ComponentVector) int {
		return strings.Compare(a.Name, b.Name)
	})
	return result, nil
}

func (c *Components) addGLKComponentResources(cref ComponentReference, cv *utilscomponentvector.ComponentVector) error {
	m := make(map[string]*utilscomponentvector.ResourceData)
	ociImageRefs := make(map[string]string)
	imageMaps := make(map[string]string)
	if resources := c.GetResources(cref); len(resources) > 0 {
		for _, res := range resources {
			switch res.Type {
			case ResourceTypeOCIImage:
				if !ptr.Deref(res.Local, false) {
					// external images are only relevant for imageVectorOverwrite
					continue
				}
				data := ensureResourceData(m, res.Name)
				data.OCIImage = &utilscomponentvector.OCIImage{Ref: new(res.Value)}
				ociImageRefs[res.Name] = res.Value
				if alias := ptr.Deref(res.Alias, ""); alias != "" {
					data = ensureResourceData(m, alias)
					data.OCIImage = &utilscomponentvector.OCIImage{Ref: new(res.Value)}
					ociImageRefs[alias] = res.Value
				}
			case ResourceTypeHelmChart:
				data := ensureResourceData(m, res.Name)
				data.HelmChart = &utilscomponentvector.HelmChart{Ref: new(res.Value)}
			case ResourceTypeHelmChartImageMap:
				imageMaps[res.Name] = res.Value
			default:
				continue
			}
		}
	}

	for name, value := range imageMaps {
		data := ensureResourceData(m, name)
		if err := insertDataFromHelmChartImageMap(data, value, ociImageRefs); err != nil {
			return fmt.Errorf("could not insert data from helm chart image map %s for component %s: %w", name, cref, err)
		}
	}

	cv.Resources = dashToCamelCaseForMapKeys(m)

	return nil
}

func (c *Components) addGLKImageVectorOverwrite(cref ComponentReference, cv *utilscomponentvector.ComponentVector) error {
	imageSources, err := c.GetImageVector(cref, false)
	if err != nil {
		return fmt.Errorf("could not get image vector for component %s: %w", cref, err)
	}
	if len(imageSources) > 0 {
		cv.ImageVectorOverwrite = &utilscomponentvector.ImageVectorOverwrite{
			Images: imageSources,
		}
	}

	return nil
}

func (c *Components) addGLKComponentsImageOverwrites(cref ComponentReference, cv *utilscomponentvector.ComponentVector) error {
	var componentsImageOverwrites utilscomponentvector.ComponentImageVectorOverwrites
	for _, dep := range c.dependencies[cref] {
		if dep.ComponentReference == cref {
			continue
		}
		componentImageSources, err := c.GetImageVector(dep.ComponentReference, false)
		if err != nil {
			return fmt.Errorf("could not get image vector for dependent component %s of component %s: %w", dep.ComponentReference, cref, err)
		}
		if len(componentImageSources) == 0 {
			continue
		}
		componentsImageOverwrites.Components = append(componentsImageOverwrites.Components, utilscomponentvector.ComponentImageVectorOverwrite{
			Name: dep.LocalName,
			ImageVectorOverwrite: utilscomponentvector.ImageVectorOverwrite{
				Images: componentImageSources,
			},
		})
	}

	if len(componentsImageOverwrites.Components) > 0 {
		cv.ComponentImageVectorOverwrites = &componentsImageOverwrites
	}
	return nil
}

// checkUniqueVersions fails if a component resolves to more than one version, as components.yaml can only hold one
// and a second version could be injected by any walked descriptor (e.g. via the extra component references label).
func (c *Components) checkUniqueVersions(versionsByName map[string][]ComponentReference) error {
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(versionsByName)) {
		crefs := versionsByName[name]
		if len(crefs) < 2 {
			continue
		}
		details := make([]string, 0, len(crefs))
		for _, cref := range crefs {
			details = append(details, fmt.Sprintf("%s (referenced by %v)", cref, c.GetDependents(cref)))
		}
		errs = append(errs, fmt.Errorf("component %s resolves to multiple versions: %s", name, strings.Join(details, ", ")))
	}
	return errors.Join(errs...)
}

// GetDependents returns all components that depend on the given component.
func (c *Components) GetDependents(cref ComponentReference) []ComponentReference {
	c.lock.Lock()
	defer c.lock.Unlock()

	set := c.dependents[cref]
	if set.Len() == 0 {
		return nil
	}
	array := set.UnsortedList()
	slices.Sort(array)
	return array
}

func (c *Components) getImageVector(cref ComponentReference, originalRef bool) ([]imagevector.ImageSource, error) {
	c.lock.Lock()
	defer c.lock.Unlock()

	var images []imagevector.ImageSource
	for _, dep := range c.dependencies[cref] {
		for _, imgex := range dep.ImageVector {
			lookupOnly := imgex.LookupOnly
			mappedImages := c.mappedImages[cref]
			mappedName := ""
			if lookupOnly && mappedImages != nil {
				if idx := slices.IndexFunc(mappedImages, func(img *ocmimagevector.ExtendedImageSource) bool {
					return img.Name == imgex.Name || img.ResourceID != nil && img.ResourceID.Name == imgex.Name
				}); idx != -1 {
					mappedName = mappedImages[idx].Name
				}
			}
			if lookupOnly && mappedName == "" {
				continue
			}
			img := imgex.ImageSource
			if mappedName != "" {
				img.Name = mappedName
			}
			imgOriginalRef := imgex.OriginalRef
			if imgex.ReferencedComponent != nil {
				name := imgex.Name
				if imgex.ResourceID != nil {
					name = imgex.ResourceID.Name
				}
				found := false
			lookup:
				for _, dep := range c.dependencies[ComponentReference(*imgex.ReferencedComponent)] {
					for _, img2 := range dep.ImageVector {
						if img2.EffectiveResourceName() == name {
							img = img2.ImageSource
							imgOriginalRef = img2.OriginalRef
							img.Name = imgex.Name
							img.TargetVersion = imgex.TargetVersion
							found = true
							break lookup
						}
					}
				}
				if !found {
					var names []string
					for _, dep := range c.dependencies[ComponentReference(*imgex.ReferencedComponent)] {
						for _, img2 := range dep.ImageVector {
							names = append(names, img2.EffectiveResourceName())
						}
					}
					return nil, fmt.Errorf("could not find image %q in referenced component %q: [%s]", name, *imgex.ReferencedComponent, strings.Join(names, ", "))
				}
			}
			if img.Ref != nil && img.Repository != nil && img.Tag != nil {
				img.Ref = nil // avoid duplication
			}
			if originalRef && imgOriginalRef != nil {
				parts := strings.SplitN(*imgOriginalRef, ":", 2)
				if len(parts) != 2 {
					return nil, fmt.Errorf("could not split original reference %s", *imgOriginalRef)
				}
				img.Repository = &parts[0]
				img.Tag = &parts[1]
			}
			images = append(images, img)
		}
	}
	if len(images) == 0 {
		return nil, nil
	}

	SortImageSources(images)
	return images, nil
}

// GetImageVector returns the image vector for the given component reference.
// If originalRef is true, the original image references are used if available.
func (c *Components) GetImageVector(cref ComponentReference, originalRef bool) ([]imagevector.ImageSource, error) {
	images, err := c.getImageVector(cref, originalRef)
	if err != nil {
		return nil, err
	}
	mappedImages := c.mappedImages[cref]
	if len(mappedImages) > 0 {
		mappedNames := make(map[string]string)
		for _, img := range mappedImages {
			if img.Repository != nil {
				mappedNames[*img.Repository] = img.Name
			}
		}
		kubernetesCompRef, err := c.getKubernetesComponentRef()
		if err != nil {
			return nil, err
		}
		kubernetesImages, err := c.getImageVector(kubernetesCompRef, originalRef)
		if err != nil {
			return nil, err
		}
		for _, image := range kubernetesImages {
			if name, ok := mappedNames[image.Name]; ok {
				clone := image
				clone.Name = name
				clone.TargetVersion = image.Version
				images = append(images, clone)
			}
		}
	}

	SortImageSources(images)
	return images, nil
}

func (c *Components) getKubernetesComponentRef() (ComponentReference, error) {
	if c.kubernetesComponent != nil {
		return *c.kubernetesComponent, nil
	}
	return "", fmt.Errorf("could not determine kubernetes component reference")
}

// GetRootComponents returns all root components (those without any dependents).
func (c *Components) GetRootComponents() []ComponentReference {
	var roots []ComponentReference
	for _, dep := range c.dependencies[rootComponentReference] {
		roots = append(roots, dep.ComponentReference)
	}
	return roots
}

// ComponentsCount returns the number of components managed.
func (c *Components) ComponentsCount() int {
	c.lock.Lock()
	defer c.lock.Unlock()

	return len(c.dependents)
}

func referenceToComponentReferenceWithImageSource(ref descriptorruntime.Reference) (cref ComponentReference, img *ocmimagevector.ExtendedImageSource, err error) {
	cref = ComponentReference(fmt.Sprintf("%s:%s", ref.Component, ref.Version))
	for _, label := range ref.Labels {
		if label.Name == LabelImageVectorImages {
			img, err = rawToImageSource(label.Value)
			if img != nil {
				// needed for image overwrite lookup later
				img.ReferencedComponent = new(string(cref))
			}
			return
		}
	}
	return
}

func descriptorToComponentReference(descriptor *descriptorruntime.Descriptor) ComponentReference {
	return ComponentReference(fmt.Sprintf("%s:%s", descriptor.Component.Name, descriptor.Component.Version))
}

func rawToImageSource(value json.RawMessage) (*ocmimagevector.ExtendedImageSource, error) {
	images, err := rawToImageSources(value)
	if err != nil {
		return nil, err
	}
	switch len(images) {
	case 1:
		return images[0], nil
	case 0:
		return nil, nil
	default:
		return nil, fmt.Errorf("expected 1 or 0 images, got %d", len(images))
	}
}

func rawToImageSources(value json.RawMessage) ([]*ocmimagevector.ExtendedImageSource, error) {
	data, err := value.MarshalJSON()
	if err != nil {
		return nil, err
	}
	if string(data) == "null" {
		return nil, nil
	}
	obj := &ocmimagevector.ExtendedImageVector{}
	err = json.Unmarshal(data, obj)
	if err != nil {
		return nil, err
	}
	return obj.Images, nil
}

func resourceToImageSource(res descriptorruntime.Resource, repoHost string) (*ocmimagevector.ExtendedImageSource, error) {
	if res.Type != ResourceTypeOCIImage {
		return nil, nil
	}

	var (
		src ocmimagevector.ExtendedImageSource
		err error
	)
	for _, value := range res.Labels {
		switch value.Name {
		case LabelNameImageVectorName:
			src.Name, err = toString(value.Value)
			src.ResourceName = res.Name
		case labelNameImageVectorRepository:
			src.Repository, err = toStringPtr(value.Value)
		case labelNameImageVectorSourceRepository:
			// ignore
		case labelNameImageVectorTargetVersion:
			src.TargetVersion, err = toStringPtr(value.Value)
		case labelNameCveCategorisation:
			src.Labels = append(src.Labels, value)
		case LabelNameOriginalRef:
			src.OriginalRef, err = toStringPtr(value.Value)
		default:
			// ignore
		}
		if err != nil {
			return nil, fmt.Errorf("failed to convert label %s to string: %w", value.Name, err)
		}
	}
	if src.Name == "" {
		src.Name = res.Name
		src.LookupOnly = true
	}
	imageReference, err := extractImageReference(res, repoHost)
	if err != nil {
		return nil, err
	}
	src.Ref = &imageReference
	repo, tag, err := helpers.SplitOCIImageReference(imageReference)
	if err != nil {
		return nil, fmt.Errorf("failed to split ref %s: %w", imageReference, err)
	}
	src.Repository = &repo
	src.Tag = &tag
	if res.Version != "" {
		src.Version = &res.Version
	}
	src.Local = res.Relation == descriptorruntime.LocalRelation
	return &src, nil
}

func extractImageReference(res descriptorruntime.Resource, repoHost string) (string, error) {
	var imageReference string
	switch a := res.Access.(type) {
	case *ociaccess.RelativeOciReference:
		// Relative OCI references carry only a sub-path; prepend the component's repository host to form a fully-qualified image reference.
		imageReference = strings.TrimRight(repoHost, "/") + "/" + strings.TrimLeft(a.Reference, "/")
	case *accessv1.OCIImage:
		imageReference = a.ImageReference
	default:
		// Access not yet converted to a typed value (e.g., still a *runtime.Raw); convert via the scheme.
		converted, err := ociaccess.DefaultScheme.NewObject(res.Access.GetType())
		if err != nil {
			return "", fmt.Errorf("unsupported access type %q for resource %s: %w", res.Access.GetType().Name, res.Name, err)
		}
		if err := ociaccess.DefaultScheme.Convert(res.Access, converted); err != nil {
			return "", err
		}
		switch c := converted.(type) {
		case *ociaccess.RelativeOciReference:
			imageReference = strings.TrimRight(repoHost, "/") + "/" + strings.TrimLeft(c.Reference, "/")
		case *accessv1.OCIImage:
			imageReference = c.ImageReference
		default:
			return "", fmt.Errorf("unsupported access type %T for resource %s", converted, res.Name)
		}
	}
	return imageReference, nil
}

func toString(value json.RawMessage) (string, error) {
	ps, err := toStringPtr(value)
	return ptr.Deref(ps, ""), err
}

func toStringPtr(value json.RawMessage) (*string, error) {
	data, err := value.MarshalJSON()
	if err != nil {
		return nil, err
	}
	if string(data) == "null" {
		return nil, nil
	}
	var s string
	err = json.Unmarshal(data, &s)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// SortImageSources sorts image sources by name and target version.
func SortImageSources(images []imagevector.ImageSource) {
	slices.SortFunc(images, func(a, b imagevector.ImageSource) int {
		cmp := strings.Compare(a.Name, b.Name)
		if cmp != 0 {
			return cmp
		}
		return strings.Compare(ptr.Deref(a.TargetVersion, ""), ptr.Deref(b.TargetVersion, ""))
	})
}

func ensureResourceData(m map[string]*utilscomponentvector.ResourceData, resourceName string) *utilscomponentvector.ResourceData {
	res, exists := m[resourceName]
	if !exists {
		res = &utilscomponentvector.ResourceData{}
		m[resourceName] = res
	}
	return res
}

func insertDataFromHelmChartImageMap(resourceData *utilscomponentvector.ResourceData, value string, ociImageReferences map[string]string) error {
	data, err := helpers.ParseHelmChartImageMap([]byte(value))
	if err != nil {
		return err
	}
	result := map[string]any{}
	for _, imgMapping := range data.ImageMapping {
		current := map[string]any{}
		result[imgMapping.Resource.Name] = current
		ref := ociImageReferences[imgMapping.Resource.Name]
		if ref == "" {
			return fmt.Errorf("OCI image reference for resource '%s' not found", imgMapping.Resource.Name)
		}
		repository, tag, err := helpers.SplitOCIImageReference(ref)
		if err != nil {
			return fmt.Errorf("invalid OCI image reference '%s' for resource '%s'", ref, imgMapping.Resource.Name)
		}
		addEntryWithDotKey(current, imgMapping.Repository, repository)
		addEntryWithDotKey(current, imgMapping.Tag, tag)
	}
	if resourceData.HelmChart == nil {
		return fmt.Errorf("resource data for helm chart image map does not contain helm chart data")
	}
	resourceData.HelmChart.ImageMap = result
	return nil
}

func addEntryWithDotKey(m map[string]any, key, value string) {
	parts := strings.Split(key, ".")
	addEntry(value, m, parts...)
}

func addEntry(value string, m map[string]any, keys ...string) {
	if len(keys) < 1 {
		return
	}
	current := m
	for _, key := range keys[:len(keys)-1] {
		if _, exists := current[key]; !exists {
			current[key] = make(map[string]any)
		}
		current = current[key].(map[string]any)
	}
	current[keys[len(keys)-1]] = value
}

func dashToCamelCaseForMapKeys(m map[string]*utilscomponentvector.ResourceData) map[string]utilscomponentvector.ResourceData {
	result := make(map[string]utilscomponentvector.ResourceData)
	for key, value := range m {
		newKey := helpers.DashToCamelCase(key)
		if value.HelmChart != nil && value.HelmChart.ImageMap != nil {
			value.HelmChart.ImageMap = helpers.DashToCamelCaseForMapKeys(value.HelmChart.ImageMap)
		}
		result[newKey] = *value
	}
	return result
}

type extraComponentReference struct {
	ComponentReference struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"component_reference"`
}

// extraReferences extracts extra component references from the descriptor's labels.
func extraReferences(descriptor *descriptorruntime.Descriptor) ([]extraComponentReference, error) {
	for _, label := range descriptor.Component.Labels {
		if label.Name == LabelExtraComponentReferences {
			var refs []extraComponentReference
			data, err := label.Value.MarshalJSON()
			if err != nil {
				return nil, fmt.Errorf("failed to marshal label value: %w", err)
			}
			err = json.Unmarshal(data, &refs)
			if err != nil {
				return nil, fmt.Errorf("failed to unmarshal label value into []extraComponentReference: %w", err)
			}
			return refs, nil
		}
	}
	return nil, nil
}
