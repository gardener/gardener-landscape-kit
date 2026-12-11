// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package componentvector_test

import (
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/afero"
	"k8s.io/utils/ptr"

	. "github.com/gardener/gardener-landscape-kit/pkg/utils/componentvector"
)

var _ = Describe("Component Vector", func() {
	Describe("#NewWithOverride without override", func() {
		It("should successfully create a component vector from valid YAML", func() {
			yaml := `
components:
  - name: component1
    sourceRepository: https://github.com/org/repo1
    version: 1.0.0
  - name: component2
    sourceRepository: https://github.com/org/repo2
    version: 2.0.0
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).NotTo(HaveOccurred())
			Expect(cv).NotTo(BeNil())
		})

		It("should successfully create a component vector with a single component", func() {
			yaml := `
components:
  - name: single-component
    sourceRepository: https://github.com/org/repo
    version: 1.0.0
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).NotTo(HaveOccurred())
			Expect(cv).NotTo(BeNil())
		})

		It("should fail with invalid YAML syntax", func() {
			yaml := `
components:
  - name: component1
    sourceRepository: https://github.com/org/repo1
    version: 1.0.0
  invalid yaml syntax here!!!
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(MatchError(`failed to parse base component vector: error converting YAML to JSON: yaml: line 7: could not find expected ':'`))
			Expect(cv).To(BeNil())
		})

		It("should fail with empty components list", func() {
			yaml := `
components: []
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(MatchError("invalid base component vector: [].components: Required value: at least one component must be specified"))
			Expect(cv).To(BeNil())
		})

		It("should fail when component name is missing", func() {
			yaml := `
components:
  - name: ""
    sourceRepository: https://github.com/org/repo
    version: 1.0.0
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(MatchError("invalid base component vector: [].components[0].name: Required value: component name must not be empty"))
			Expect(cv).To(BeNil())
		})

		It("should fail when source repository is missing", func() {
			yaml := `
components:
  - name: component1
    sourceRepository: ""
    version: 1.0.0
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(MatchError("invalid base component vector: [].components[0].sourceRepository: Required value: source repository must not be empty"))
			Expect(cv).To(BeNil())
		})

		It("should fail when version is missing", func() {
			yaml := `
components:
  - name: component1
    sourceRepository: https://github.com/org/repo
    version: ""
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(MatchError("invalid base component vector: [].components[0].version: Required value: component version must not be empty"))
			Expect(cv).To(BeNil())
		})

		It("should fail with duplicate component names", func() {
			yaml := `
components:
  - name: duplicate
    sourceRepository: https://github.com/org/repo1
    version: 1.0.0
  - name: duplicate
    sourceRepository: https://github.com/org/repo2
    version: 2.0.0
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(MatchError(`invalid base component vector: [].components[1].name: Duplicate value: "duplicate"`))
			Expect(cv).To(BeNil())
		})

		It("should fail with invalid source repository URL", func() {
			yaml := `
components:
  - name: component1
    sourceRepository: not-a-valid-url
    version: 1.0.0
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(MatchError(`invalid base component vector: [].components[0].sourceRepository: Invalid value: "not-a-valid-url": must have a valid URL scheme (e.g., https, http)`))
			Expect(cv).To(BeNil())
		})

		It("should fail with source repository URL without scheme", func() {
			yaml := `
components:
  - name: component1
    sourceRepository: github.com/org/repo
    version: 1.0.0
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(MatchError(`invalid base component vector: [].components[0].sourceRepository: Invalid value: "github.com/org/repo": must have a valid URL scheme (e.g., https, http)`))
			Expect(cv).To(BeNil())
		})

		It("should fail with multiple validation errors", func() {
			yaml := `
components:
  - name: ""
    sourceRepository: invalid-url
    version: ""
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(HaveOccurred())
			// The aggregate error should contain multiple validation errors
			Expect(err.Error()).To(SatisfyAny(
				ContainSubstring("name"),
				ContainSubstring("sourceRepository"),
				ContainSubstring("version"),
			))
			Expect(cv).To(BeNil())
		})

		It("should fail with empty input", func() {
			cv, err := NewWithOverride([]byte{}, nil)
			Expect(err).To(MatchError("invalid base component vector: [].components: Required value: at least one component must be specified"))
			Expect(cv).To(BeNil())
		})
	})

	Describe("#NewWithOverride with override", func() {
		const baseYAML = `
components:
  - name: component1
    sourceRepository: https://github.com/org/repo1
    version: 1.0.0
  - name: component2
    sourceRepository: https://github.com/org/repo2
    version: 2.0.0
  - name: component3
    sourceRepository: https://github.com/org/repo3
    version: 3.0.0
`

		It("should override a single component version", func() {
			overrideYAML := `
components:
  - name: component2
    sourceRepository: https://github.com/org/repo2
    version: 2.99.0
`
			cv, err := NewWithOverride([]byte(baseYAML), []byte(overrideYAML))
			Expect(err).NotTo(HaveOccurred())
			Expect(cv).NotTo(BeNil())

			v, ok := cv.FindComponentVersion("component1")
			Expect(ok).To(BeTrue())
			Expect(v).To(Equal("1.0.0"))

			v, ok = cv.FindComponentVersion("component2")
			Expect(ok).To(BeTrue())
			Expect(v).To(Equal("2.99.0"), "component2 should be overridden")

			v, ok = cv.FindComponentVersion("component3")
			Expect(ok).To(BeTrue())
			Expect(v).To(Equal("3.0.0"))
		})

		It("should override multiple component versions", func() {
			overrideYAML := `
components:
  - name: component1
    sourceRepository: https://github.com/org/repo1
    version: 1.99.0
  - name: component3
    sourceRepository: https://github.com/org/repo3
    version: 3.99.0
`
			cv, err := NewWithOverride([]byte(baseYAML), []byte(overrideYAML))
			Expect(err).NotTo(HaveOccurred())

			v, _ := cv.FindComponentVersion("component1")
			Expect(v).To(Equal("1.99.0"))
			v, _ = cv.FindComponentVersion("component2")
			Expect(v).To(Equal("2.0.0"), "component2 should remain unchanged")
			v, _ = cv.FindComponentVersion("component3")
			Expect(v).To(Equal("3.99.0"))
		})

		It("should override multiple component versions from multiple overrides", func() {
			baseOverrideYAML := `
components:
  - name: component1
    sourceRepository: https://github.com/org/repo1
    version: 1.99.0
  - name: component3
    sourceRepository: https://github.com/org/repo3
    version: 3.99.0
`

			landscapeOverrideYAML := `
components:
  - name: component1
    sourceRepository: https://github.com/org/repo1
    version: 1.100.0
  - name: component2
    sourceRepository: https://github.com/org/repo3
    version: 2.34.0
`
			cv, err := NewWithOverride([]byte(baseYAML), []byte(baseOverrideYAML), []byte(landscapeOverrideYAML))
			Expect(err).NotTo(HaveOccurred())

			v, _ := cv.FindComponentVersion("component1")
			Expect(v).To(Equal("1.100.0"))
			v, _ = cv.FindComponentVersion("component2")
			Expect(v).To(Equal("2.34.0"))
			v, _ = cv.FindComponentVersion("component3")
			Expect(v).To(Equal("3.99.0"))
		})

		It("should append a new component not present in base", func() {
			overrideYAML := `
components:
  - name: new-component
    sourceRepository: https://github.com/org/new
    version: 0.1.0
`
			cv, err := NewWithOverride([]byte(baseYAML), []byte(overrideYAML))
			Expect(err).NotTo(HaveOccurred())

			v, ok := cv.FindComponentVersion("new-component")
			Expect(ok).To(BeTrue())
			Expect(v).To(Equal("0.1.0"))

			// Base components still present
			_, ok = cv.FindComponentVersion("component1")
			Expect(ok).To(BeTrue())
		})

		It("should return base unchanged when override is empty", func() {
			overrideYAML := `components: []`
			cv, err := NewWithOverride([]byte(baseYAML), []byte(overrideYAML))
			Expect(err).NotTo(HaveOccurred())

			Expect(cv.ComponentNames()).To(ConsistOf("component1", "component2", "component3"))
		})

		It("should fail when the base YAML is invalid", func() {
			cv, err := NewWithOverride([]byte(`components: []`), []byte(`components:
  - name: x
    version: 1.0.0`))
			Expect(err).To(HaveOccurred())
			Expect(cv).To(BeNil())
		})

		It("should fail when an override lists a component twice", func() {
			overrideYAML := `
components:
  - name: component2
    version: 2.100.0
  - name: component2
    version: 2.99.0
`
			cv, err := NewWithOverride([]byte(baseYAML), []byte(overrideYAML))
			Expect(err).To(MatchError(ContainSubstring(`components[1].name: Duplicate value: "component2"`)))
			Expect(cv).To(BeNil())
		})

		It("should fail when a new override entry has an empty version", func() {
			overrideYAML := `
components:
  - name: component4
    version: ""
`
			cv, err := NewWithOverride([]byte(baseYAML), []byte(overrideYAML))
			Expect(err).To(HaveOccurred())
			Expect(cv).To(BeNil())
		})

		It("should merge overridden items even with omitted version field", func() {
			overrideYAML := `
components:
  - name: component2
`
			cv, err := NewWithOverride([]byte(baseYAML), []byte(overrideYAML))
			Expect(err).NotTo(HaveOccurred())
			Expect(cv).NotTo(BeNil())
			version, ok := cv.FindComponentVersion("component2")
			Expect(ok).To(BeTrue())
			Expect(version).To(Equal("2.0.0"))
		})
	})

	Describe("#FindComponentVersion", func() {
		var cv Interface

		BeforeEach(func() {
			yaml := `
components:
  - name: component1
    sourceRepository: https://github.com/org/repo1
    version: 1.0.0
  - name: component2
    sourceRepository: https://github.com/org/repo2
    version: 2.5.3
  - name: gardener
    sourceRepository: https://github.com/gardener/gardener
    version: v1.134.1
`
			var err error
			cv, err = NewWithOverride([]byte(yaml))
			Expect(err).NotTo(HaveOccurred())
			Expect(cv).NotTo(BeNil())
		})

		It("should find the version of an existing component", func() {
			version, exists := cv.FindComponentVersion("component1")
			Expect(exists).To(BeTrue())
			Expect(version).To(Equal("1.0.0"))
		})

		It("should find the version of another existing component", func() {
			version, exists := cv.FindComponentVersion("component2")
			Expect(exists).To(BeTrue())
			Expect(version).To(Equal("2.5.3"))
		})

		It("should find the version of a component with semantic versioning", func() {
			version, exists := cv.FindComponentVersion("gardener")
			Expect(exists).To(BeTrue())
			Expect(version).To(Equal("v1.134.1"))
		})

		It("should return an error when component is not exists", func() {
			version, exists := cv.FindComponentVersion("non-existent-component")
			Expect(exists).To(BeFalse())
			Expect(version).To(Equal(""))
		})

		It("should return an error for empty component name", func() {
			version, exists := cv.FindComponentVersion("")
			Expect(exists).To(BeFalse())
			Expect(version).To(Equal(""))
		})
	})

	Describe("#FindComponentVector", func() {
		var cv Interface

		BeforeEach(func() {
			yaml := `
components:
  - name: component1
    sourceRepository: https://github.com/org/repo1
    version: 1.0.0
`
			var err error
			cv, err = NewWithOverride([]byte(yaml))
			Expect(err).NotTo(HaveOccurred())
			Expect(cv).NotTo(BeNil())
		})

		It("should find the ComponentVector of an existing component", func() {
			component := cv.FindComponentVector("component1")
			Expect(component).NotTo(BeNil())
			Expect(component.Name).To(Equal("component1"))
			Expect(component.SourceRepository).To(Equal(new("https://github.com/org/repo1")))
			Expect(component.Version).To(Equal("1.0.0"))
		})

		It("should return nil when component does not exist", func() {
			component := cv.FindComponentVector("non-existent-component")
			Expect(component).To(BeNil())
		})
	})

	Describe("#ComponentNames", func() {
		var cv Interface

		BeforeEach(func() {
			yaml := `
components:
  - name: component2
    sourceRepository: https://github.com/org/repo2
    version: 2.5.3
  - name: component1
    sourceRepository: https://github.com/org/repo1
    version: 1.0.0
`
			var err error
			cv, err = NewWithOverride([]byte(yaml))
			Expect(err).NotTo(HaveOccurred())
			Expect(cv).NotTo(BeNil())
		})

		It("should return the sorted component names", func() {
			Expect(cv.ComponentNames()).To(Equal([]string{"component1", "component2"}))
		})
	})
})

var _ = Describe("Component Vector", func() {
	Describe("#New", func() {
		It("should successfully create a component vector from valid YAML", func() {
			yaml := `
components:
  - name: component1
    sourceRepository: https://github.com/org/repo1
    version: 1.0.0
  - name: component2
    sourceRepository: https://github.com/org/repo2
    version: 2.0.0
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).NotTo(HaveOccurred())
			Expect(cv).NotTo(BeNil())
		})

		It("should successfully create a component vector with a single component", func() {
			yaml := `
components:
  - name: single-component
    sourceRepository: https://github.com/org/repo
    version: 1.0.0
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).NotTo(HaveOccurred())
			Expect(cv).NotTo(BeNil())
		})

		It("should fail with invalid YAML syntax", func() {
			yaml := `
components:
  - name: component1
    sourceRepository: https://github.com/org/repo1
    version: 1.0.0
  invalid yaml syntax here!!!
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(MatchError(`failed to parse base component vector: error converting YAML to JSON: yaml: line 7: could not find expected ':'`))
			Expect(cv).To(BeNil())
		})

		It("should fail with empty components list", func() {
			yaml := `
components: []
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(MatchError("invalid base component vector: [].components: Required value: at least one component must be specified"))
			Expect(cv).To(BeNil())
		})

		It("should fail when component name is missing", func() {
			yaml := `
components:
  - name: ""
    sourceRepository: https://github.com/org/repo
    version: 1.0.0
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(MatchError("invalid base component vector: [].components[0].name: Required value: component name must not be empty"))
			Expect(cv).To(BeNil())
		})

		It("should fail when source repository is missing", func() {
			yaml := `
components:
  - name: component1
    sourceRepository: ""
    version: 1.0.0
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(MatchError("invalid base component vector: [].components[0].sourceRepository: Required value: source repository must not be empty"))
			Expect(cv).To(BeNil())
		})

		It("should fail when version is missing", func() {
			yaml := `
components:
  - name: component1
    sourceRepository: https://github.com/org/repo
    version: ""
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(MatchError("invalid base component vector: [].components[0].version: Required value: component version must not be empty"))
			Expect(cv).To(BeNil())
		})

		It("should fail with duplicate component names", func() {
			yaml := `
components:
  - name: duplicate
    sourceRepository: https://github.com/org/repo1
    version: 1.0.0
  - name: duplicate
    sourceRepository: https://github.com/org/repo2
    version: 2.0.0
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(MatchError(`invalid base component vector: [].components[1].name: Duplicate value: "duplicate"`))
			Expect(cv).To(BeNil())
		})

		It("should fail with invalid source repository URL", func() {
			yaml := `
components:
  - name: component1
    sourceRepository: not-a-valid-url
    version: 1.0.0
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(MatchError(`invalid base component vector: [].components[0].sourceRepository: Invalid value: "not-a-valid-url": must have a valid URL scheme (e.g., https, http)`))
			Expect(cv).To(BeNil())
		})

		It("should fail with source repository URL without scheme", func() {
			yaml := `
components:
  - name: component1
    sourceRepository: github.com/org/repo
    version: 1.0.0
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(MatchError(`invalid base component vector: [].components[0].sourceRepository: Invalid value: "github.com/org/repo": must have a valid URL scheme (e.g., https, http)`))
			Expect(cv).To(BeNil())
		})

		It("should fail with multiple validation errors", func() {
			yaml := `
components:
  - name: ""
    sourceRepository: invalid-url
    version: ""
`
			cv, err := NewWithOverride([]byte(yaml))
			Expect(err).To(HaveOccurred())
			// The aggregate error should contain multiple validation errors
			Expect(err.Error()).To(SatisfyAny(
				ContainSubstring("name"),
				ContainSubstring("sourceRepository"),
				ContainSubstring("version"),
			))
			Expect(cv).To(BeNil())
		})

		It("should fail with empty input", func() {
			cv, err := NewWithOverride([]byte{}, nil)
			Expect(err).To(MatchError("invalid base component vector: [].components: Required value: at least one component must be specified"))
			Expect(cv).To(BeNil())
		})
	})

	Describe("#FindComponentVersion", func() {
		var cv Interface

		BeforeEach(func() {
			yaml := `
components:
  - name: component1
    sourceRepository: https://github.com/org/repo1
    version: 1.0.0
  - name: component2
    sourceRepository: https://github.com/org/repo2
    version: 2.5.3
  - name: gardener
    sourceRepository: https://github.com/gardener/gardener
    version: v1.134.1
`
			var err error
			cv, err = NewWithOverride([]byte(yaml))
			Expect(err).NotTo(HaveOccurred())
			Expect(cv).NotTo(BeNil())
		})

		It("should find the version of an existing component", func() {
			version, exists := cv.FindComponentVersion("component1")
			Expect(exists).To(BeTrue())
			Expect(version).To(Equal("1.0.0"))
		})

		It("should find the version of another existing component", func() {
			version, exists := cv.FindComponentVersion("component2")
			Expect(exists).To(BeTrue())
			Expect(version).To(Equal("2.5.3"))
		})

		It("should find the version of a component with semantic versioning", func() {
			version, exists := cv.FindComponentVersion("gardener")
			Expect(exists).To(BeTrue())
			Expect(version).To(Equal("v1.134.1"))
		})

		It("should return an error when component is not exists", func() {
			version, exists := cv.FindComponentVersion("non-existent-component")
			Expect(exists).To(BeFalse())
			Expect(version).To(Equal(""))
		})

		It("should return an error for empty component name", func() {
			version, exists := cv.FindComponentVersion("")
			Expect(exists).To(BeFalse())
			Expect(version).To(Equal(""))
		})
	})

	Describe("#FindComponentVector", func() {
		var cv Interface

		BeforeEach(func() {
			yaml := `
components:
  - name: component1
    sourceRepository: https://github.com/org/repo1
    version: 1.0.0
`
			var err error
			cv, err = NewWithOverride([]byte(yaml))
			Expect(err).NotTo(HaveOccurred())
			Expect(cv).NotTo(BeNil())
		})

		It("should find the ComponentVector of an existing component", func() {
			component := cv.FindComponentVector("component1")
			Expect(component).NotTo(BeNil())
			Expect(component.Name).To(Equal("component1"))
			Expect(component.SourceRepository).To(Equal(new("https://github.com/org/repo1")))
			Expect(component.Version).To(Equal("1.0.0"))
		})

		It("should return nil when component does not exist", func() {
			component := cv.FindComponentVector("non-existent-component")
			Expect(component).To(BeNil())
		})
	})

	Describe("#ComponentNames", func() {
		var cv Interface

		BeforeEach(func() {
			yaml := `
components:
  - name: component2
    sourceRepository: https://github.com/org/repo2
    version: 2.5.3
  - name: component1
    sourceRepository: https://github.com/org/repo1
    version: 1.0.0
`
			var err error
			cv, err = NewWithOverride([]byte(yaml))
			Expect(err).NotTo(HaveOccurred())
			Expect(cv).NotTo(BeNil())
		})

		It("should return the sorted component names", func() {
			Expect(cv.ComponentNames()).To(Equal([]string{"component1", "component2"}))
		})
	})

	Describe("#ReadComponentVectorMetadata", func() {
		var (
			targetPath string
			fs         afero.Afero
		)

		BeforeEach(func() {
			targetPath = "/tmp/target"
			fs = afero.Afero{Fs: afero.NewMemMapFs()}
		})

		It("should return nil when the metadata file does not exist", func() {
			cv, err := ReadComponentVectorMetadata(targetPath, fs)
			Expect(err).NotTo(HaveOccurred())
			Expect(cv).To(BeNil())
		})

		It("should read back what WriteComponentVectorMetadata wrote", func() {
			baseYAML := []byte(`
components:
  - name: github.com/gardener/gardener
    sourceRepository: https://github.com/gardener/gardener
    version: v1.148.0
  - name: github.com/gardener/gardener-landscape-kit
    sourceRepository: https://github.com/gardener/gardener-landscape-kit
    version: v0.2.0
`)
			cv, err := NewWithOverride(baseYAML)
			Expect(err).NotTo(HaveOccurred())

			Expect(WriteComponentVectorMetadata(cv, targetPath, fs)).To(Succeed())

			got, err := ReadComponentVectorMetadata(targetPath, fs)
			Expect(err).NotTo(HaveOccurred())

			version, exists := got.FindComponentVersion("github.com/gardener/gardener")
			Expect(exists).To(BeTrue())
			Expect(version).To(Equal("v1.148.0"))

			version, exists = got.FindComponentVersion("github.com/gardener/gardener-landscape-kit")
			Expect(exists).To(BeTrue())
			Expect(version).To(Equal("v0.2.0"))
		})

		It("should return all component names that were written", func() {
			baseYAML := []byte(`
components:
  - name: component-a
    sourceRepository: https://github.com/org/a
    version: v1.0.0
  - name: component-b
    sourceRepository: https://github.com/org/b
    version: v2.0.0
  - name: component-c
    sourceRepository: https://github.com/org/c
    version: v3.0.0
`)
			cv, err := NewWithOverride(baseYAML)
			Expect(err).NotTo(HaveOccurred())

			Expect(WriteComponentVectorMetadata(cv, targetPath, fs)).To(Succeed())

			got, err := ReadComponentVectorMetadata(targetPath, fs)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.ComponentNames()).To(ConsistOf("component-a", "component-b", "component-c"))
		})
	})

	Describe("#WriteComponentVectorMetadata", func() {
		var (
			cv         Interface
			targetPath string
			fs         afero.Afero
		)

		BeforeEach(func() {
			baseYAML := []byte(`
components:
  - name: github.com/gardener/gardener
    sourceRepository: https://github.com/gardener/gardener
    version: v1.148.0
  - name: github.com/gardener/gardener-landscape-kit
    sourceRepository: https://github.com/gardener/gardener-landscape-kit
    version: v0.2.0
`)
			targetPath = "/tmp/target"
			fs = afero.Afero{Fs: afero.NewMemMapFs()}

			var err error
			cv, err = NewWithOverride(baseYAML)
			Expect(err).NotTo(HaveOccurred())
		})

		It("should create the file at the correct path", func() {
			err := WriteComponentVectorMetadata(cv, targetPath, fs)
			Expect(err).NotTo(HaveOccurred())

			expectedPath := filepath.Join(targetPath, ".glk", "meta", "components.yaml")
			exists, err := fs.Exists(expectedPath)
			Expect(err).NotTo(HaveOccurred())
			Expect(exists).To(BeTrue())
		})

		It("should write valid YAML containing all component names and versions", func() {
			err := WriteComponentVectorMetadata(cv, targetPath, fs)
			Expect(err).NotTo(HaveOccurred())

			filePath := filepath.Join(targetPath, ".glk", "meta", "components.yaml")
			content, err := fs.ReadFile(filePath)
			Expect(err).NotTo(HaveOccurred())
			Expect(content).NotTo(BeEmpty())

			contentStr := string(content)
			Expect(contentStr).To(ContainSubstring("github.com/gardener/gardener"))
			Expect(contentStr).To(ContainSubstring("v1.148.0"))
			Expect(contentStr).To(ContainSubstring("github.com/gardener/gardener-landscape-kit"))
			Expect(contentStr).To(ContainSubstring("v0.2.0"))
		})

		It("should include sourceRepository in the output", func() {
			err := WriteComponentVectorMetadata(cv, targetPath, fs)
			Expect(err).NotTo(HaveOccurred())

			filePath := filepath.Join(targetPath, ".glk", "meta", "components.yaml")
			content, err := fs.ReadFile(filePath)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(content)).To(ContainSubstring("https://github.com/gardener/gardener"))
		})
	})

	Describe("#NewWithOverride deep merge within a component", func() {
		const baseYAML = `
components:
  - name: comp1
    sourceRepository: https://github.com/org/repo1
    version: 1.0.0
    resources:
      resource-a:
        ociImage:
          repository: registry.example.com/image-a
          tag: v1.0.0
      resource-b:
        ociImage:
          repository: registry.example.com/image-b
          tag: v1.0.0
    imageVectorOverwrite:
      images:
        - name: img-a
          repository: registry.example.com/img-a
          tag: v1.0.0
        - name: img-b
          repository: registry.example.com/img-b
          tag: v1.0.0
    componentImageVectorOverwrites:
      components:
        - name: sub-a
          imageVectorOverwrite:
            images:
              - name: img-x
                repository: registry.example.com/img-x
                tag: v1.0.0
              - name: img-y
                repository: registry.example.com/img-y
                tag: v1.0.0
`

		It("should deep-merge Resources: base-only keys are kept, override wins on conflict", func() {
			overrideYAML := `
components:
  - name: comp1
    resources:
      resource-a:
        ociImage:
          repository: registry.example.com/image-a
          tag: v2.0.0
      resource-c:
        ociImage:
          repository: registry.example.com/image-c
          tag: v1.0.0
`
			cv, err := NewWithOverride([]byte(baseYAML), []byte(overrideYAML))
			Expect(err).NotTo(HaveOccurred())

			vec := cv.FindComponentVector("comp1")
			Expect(vec).NotTo(BeNil())
			Expect(vec.Resources).To(HaveLen(3))
			Expect(vec.Resources["resource-a"].OCIImage.Tag).To(Equal(ptr.To("v2.0.0")), "override wins")
			Expect(vec.Resources["resource-b"].OCIImage.Tag).To(Equal(ptr.To("v1.0.0")), "base-only key kept")
			Expect(vec.Resources["resource-c"].OCIImage.Tag).To(Equal(ptr.To("v1.0.0")), "new key from override appended")
		})

		It("should deep-merge ImageVectorOverwrite: override wins on name conflict, new entries appended", func() {
			overrideYAML := `
components:
  - name: comp1
    imageVectorOverwrite:
      images:
        - name: img-b
          repository: registry.example.com/img-b
          tag: v2.0.0
        - name: img-c
          repository: registry.example.com/img-c
          tag: v1.0.0
`
			cv, err := NewWithOverride([]byte(baseYAML), []byte(overrideYAML))
			Expect(err).NotTo(HaveOccurred())

			vec := cv.FindComponentVector("comp1")
			Expect(vec).NotTo(BeNil())
			Expect(vec.ImageVectorOverwrite).NotTo(BeNil())
			images := vec.ImageVectorOverwrite.Images
			Expect(images).To(HaveLen(3))
			Expect(images[0].Name).To(Equal("img-a"), "base order: img-a first")
			Expect(images[0].Tag).To(Equal(ptr.To("v1.0.0")), "img-a unchanged")
			Expect(images[1].Name).To(Equal("img-b"), "base order: img-b second")
			Expect(images[1].Tag).To(Equal(ptr.To("v2.0.0")), "img-b updated by override")
			Expect(images[2].Name).To(Equal("img-c"), "img-c appended from override")
		})

		It("should deep-merge ComponentImageVectorOverwrites: matched subcomponents have their images merged, new subcomponents appended", func() {
			overrideYAML := `
components:
  - name: comp1
    componentImageVectorOverwrites:
      components:
        - name: sub-a
          imageVectorOverwrite:
            images:
              - name: img-x
                repository: registry.example.com/img-x
                tag: v2.0.0
              - name: img-z
                repository: registry.example.com/img-z
                tag: v1.0.0
        - name: sub-b
          imageVectorOverwrite:
            images:
              - name: img-new
                repository: registry.example.com/img-new
                tag: v1.0.0
`
			cv, err := NewWithOverride([]byte(baseYAML), []byte(overrideYAML))
			Expect(err).NotTo(HaveOccurred())

			vec := cv.FindComponentVector("comp1")
			Expect(vec).NotTo(BeNil())
			Expect(vec.ComponentImageVectorOverwrites).NotTo(BeNil())
			comps := vec.ComponentImageVectorOverwrites.Components
			Expect(comps).To(HaveLen(2))

			// sub-a: images merged
			Expect(comps[0].Name).To(Equal("sub-a"))
			subAImages := comps[0].ImageVectorOverwrite.Images
			Expect(subAImages).To(HaveLen(3))
			Expect(subAImages[0].Name).To(Equal("img-x"))
			Expect(subAImages[0].Tag).To(Equal(ptr.To("v2.0.0")), "img-x updated by override")
			Expect(subAImages[1].Name).To(Equal("img-y"))
			Expect(subAImages[1].Tag).To(Equal(ptr.To("v1.0.0")), "img-y kept from base")
			Expect(subAImages[2].Name).To(Equal("img-z"), "img-z appended from override")

			// sub-b: new subcomponent appended
			Expect(comps[1].Name).To(Equal("sub-b"))
			Expect(comps[1].ImageVectorOverwrite.Images).To(HaveLen(1))
			Expect(comps[1].ImageVectorOverwrite.Images[0].Name).To(Equal("img-new"))
		})

		It("should use override ImageVectorOverwrite as-is when base has none", func() {
			baseNoIVO := `
components:
  - name: comp1
    sourceRepository: https://github.com/org/repo1
    version: 1.0.0
`
			overrideYAML := `
components:
  - name: comp1
    imageVectorOverwrite:
      images:
        - name: img-only
          repository: registry.example.com/img-only
          tag: v1.0.0
`
			cv, err := NewWithOverride([]byte(baseNoIVO), []byte(overrideYAML))
			Expect(err).NotTo(HaveOccurred())

			vec := cv.FindComponentVector("comp1")
			Expect(vec).NotTo(BeNil())
			Expect(vec.ImageVectorOverwrite).NotTo(BeNil())
			Expect(vec.ImageVectorOverwrite.Images).To(HaveLen(1))
			Expect(vec.ImageVectorOverwrite.Images[0].Name).To(Equal("img-only"))
		})

		It("should keep base Resources when override specifies none", func() {
			overrideYAML := `
components:
  - name: comp1
    version: 2.0.0
`
			cv, err := NewWithOverride([]byte(baseYAML), []byte(overrideYAML))
			Expect(err).NotTo(HaveOccurred())

			vec := cv.FindComponentVector("comp1")
			Expect(vec).NotTo(BeNil())
			Expect(vec.Resources).To(HaveLen(2), "base resources preserved when override has none")
			Expect(vec.Version).To(Equal("2.0.0"), "version overridden")
		})

		It("should keep base ImageVectorOverwrite when override specifies none", func() {
			overrideYAML := `
components:
  - name: comp1
    version: 2.0.0
`
			cv, err := NewWithOverride([]byte(baseYAML), []byte(overrideYAML))
			Expect(err).NotTo(HaveOccurred())

			vec := cv.FindComponentVector("comp1")
			Expect(vec).NotTo(BeNil())
			Expect(vec.ImageVectorOverwrite).NotTo(BeNil())
			Expect(vec.ImageVectorOverwrite.Images).To(HaveLen(2), "base image vector overwrite preserved")
		})

		It("should keep base ComponentImageVectorOverwrites when override specifies none", func() {
			overrideYAML := `
components:
  - name: comp1
    version: 2.0.0
`
			cv, err := NewWithOverride([]byte(baseYAML), []byte(overrideYAML))
			Expect(err).NotTo(HaveOccurred())

			vec := cv.FindComponentVector("comp1")
			Expect(vec).NotTo(BeNil())
			Expect(vec.ComponentImageVectorOverwrites).NotTo(BeNil())
			Expect(vec.ComponentImageVectorOverwrites.Components).To(HaveLen(1), "base CIVO preserved")
			Expect(vec.ComponentImageVectorOverwrites.Components[0].Name).To(Equal("sub-a"))
		})
	})

	Describe("#MergeAndValidateComponents", func() {
		var baseYAML string

		BeforeEach(func() {
			baseYAML = `
components:
  - name: comp1
    version: 1.0.0
    imageVectorOverwrite:
      images:
        - name: img-only
          repository: registry.example.com/img-only
          tag: v1.0.0
          targetVersion: 1.0.0
          version: 1.0.0
        - name: img-only
          repository: registry.example.com/img-only
          tag: v1.0.1
          targetVersion: 1.0.1
          version: 1.0.1
`
		})

		It("should merge componentVectorOverrides with multiple versions correctly and maintain entries without override", func() {
			cv, err := NewWithOverride([]byte(baseYAML))
			Expect(err).NotTo(HaveOccurred())
			comp1 := cv.FindComponentVector("comp1")
			Expect(comp1).NotTo(BeNil())
			Expect(comp1.ImageVectorOverwrite.Images).To(ContainElements(
				HaveField("Version", HaveValue(Equal("1.0.0"))),
				HaveField("Version", HaveValue(Equal("1.0.1"))),
			))
		})

		It("should merge componentVectorOverrides with multiple versions correctly and maintain entries with override", func() {
			cv, err := NewWithOverride([]byte(baseYAML), []byte(baseYAML)) // Need at least one override to trigger merge function
			Expect(err).NotTo(HaveOccurred())
			comp1 := cv.FindComponentVector("comp1")
			Expect(comp1).NotTo(BeNil())
			Expect(comp1.ImageVectorOverwrite.Images).To(ContainElements(
				HaveField("Version", HaveValue(Equal("1.0.0"))),
				HaveField("Version", HaveValue(Equal("1.0.1"))),
			))
		})
	})

	Describe("#TemplateValues", func() {
		// Regression: when an ImageSource carries repository + a digest-only tag
		// (e.g. "sha256:abc..."), TemplateValues must join them with "@" not ":".
		// Previously it produced "repo:sha256:digest" instead of "repo@sha256:digest".
		It("should use '@' separator when tag is a bare digest in the images template map", func() {
			// Simulate what OCM produces after SplitOCIImageReference on a digest-pinned ref:
			// the separator is dropped, leaving tag = "sha256:<digest>".
			baseYAML := `
components:
  - name: comp1
    version: v1.0.0
    imageVectorOverwrite:
      images:
        - name: some-controller
          repository: registry.example.com/org/some-controller
          tag: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
`
			cv, err := NewWithOverride([]byte(baseYAML))
			Expect(err).NotTo(HaveOccurred())

			vals, err := cv.FindComponentVector("comp1").TemplateValues()
			Expect(err).NotTo(HaveOccurred())

			images, ok := vals["images"].(map[string]any)
			Expect(ok).To(BeTrue())
			someController, ok := images["someController"].(map[string]any)
			Expect(ok).To(BeTrue())
			Expect(someController["ref"]).To(Equal(
				"registry.example.com/org/some-controller@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			), "digest-only tag must be joined with '@', not ':'")
		})

		// Regression: tag+digest combined (e.g. "v1.0.0@sha256:...") must also use "@" before the digest.
		It("should use '@' separator when tag is a tag+digest combination in the images template map", func() {
			baseYAML := `
components:
  - name: comp1
    version: v1.0.0
    imageVectorOverwrite:
      images:
        - name: some-controller
          repository: registry.example.com/org/some-controller
          tag: "v1.0.0@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
`
			cv, err := NewWithOverride([]byte(baseYAML))
			Expect(err).NotTo(HaveOccurred())

			vals, err := cv.FindComponentVector("comp1").TemplateValues()
			Expect(err).NotTo(HaveOccurred())

			images, ok := vals["images"].(map[string]any)
			Expect(ok).To(BeTrue())
			someController, ok := images["someController"].(map[string]any)
			Expect(ok).To(BeTrue())
			Expect(someController["ref"]).To(Equal(
				"registry.example.com/org/some-controller:v1.0.0@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			), "tag+digest tag must keep ':' before the tag part and '@' before the digest part")
		})
	})
})
