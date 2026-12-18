// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package meta_test

import (
	"embed"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/format"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"

	configv1alpha1 "github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	. "github.com/gardener/gardener-landscape-kit/pkg/utils/meta"
)

var (
	//go:embed testdata
	testdata embed.FS
)

var _ = Describe("Meta Dir Config Diff", func() {
	format.CharactersAroundMismatchToInclude = 100

	Describe("#ThreeWayMergeManifest", func() {
		It("should patch only changed default values on subsequent generates and retain custom modifications", func() {
			obj := &corev1.ConfigMap{
				TypeMeta: metav1.TypeMeta{
					APIVersion: "v1",
					Kind:       "ConfigMap",
				},
				Data: map[string]string{
					"key": "value",
				},
			}

			objYaml, err := yaml.Marshal(obj)
			Expect(err).NotTo(HaveOccurred())

			newContents, err := ThreeWayMergeManifest(nil, objYaml, nil, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())

			// Modify the manifest on disk
			content := []byte(strings.ReplaceAll(string(newContents), "value", "changedValue"))

			// Patch the default object and generate again
			obj = obj.DeepCopy()
			obj.Data = map[string]string{
				"key":    "value",
				"newKey": "anotherValue",
			}

			newObjYaml, err := yaml.Marshal(obj)
			Expect(err).NotTo(HaveOccurred())

			content, err = ThreeWayMergeManifest(objYaml, newObjYaml, content, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())

			expectedConfigMapOutputWithNewKey, err := testdata.ReadFile("testdata/expected_configmap_output_newkey.yaml")
			Expect(err).NotTo(HaveOccurred())

			Expect(string(content)).To(MatchYAML(strings.ReplaceAll(string(expectedConfigMapOutputWithNewKey), "key: value", "key: changedValue")))
		})

		It("should support patching raw yaml manifests with comments", func() {
			manifestDefault, err := testdata.ReadFile("testdata/manifest-1-default.yaml")
			Expect(err).NotTo(HaveOccurred())
			manifestEdited, err := testdata.ReadFile("testdata/manifest-2-edited.yaml")
			Expect(err).NotTo(HaveOccurred())
			manifestDefaultNew, err := testdata.ReadFile("testdata/manifest-3-new-default.yaml")
			Expect(err).NotTo(HaveOccurred())
			manifestGenerated, err := testdata.ReadFile("testdata/manifest-4-expected-generated.yaml")
			Expect(err).NotTo(HaveOccurred())

			mergedManifest, err := ThreeWayMergeManifest(manifestDefault, manifestDefaultNew, manifestEdited, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(mergedManifest)).To(Equal(string(manifestGenerated)))
		})

		It("should handle a non-existent default file gracefully", func() {
			expectedDefaultConfigMapOutput, err := testdata.ReadFile("testdata/expected_configmap_output_default.yaml")
			Expect(err).NotTo(HaveOccurred())
			expectedConfigMapOutputWithNewKey, err := testdata.ReadFile("testdata/expected_configmap_output_newkey.yaml")
			Expect(err).NotTo(HaveOccurred())

			content, err := ThreeWayMergeManifest(nil, expectedConfigMapOutputWithNewKey, []byte(strings.ReplaceAll(string(expectedDefaultConfigMapOutput), "key: value", "key: newDefaultValue")), configv1alpha1.MergeModeSilent)
			Expect(err).ToNot(HaveOccurred())
			Expect(string(content)).To(Equal(strings.ReplaceAll(string(expectedConfigMapOutputWithNewKey), "key: value", "key: newDefaultValue") + "\n"))
		})

		It("should handle multiple manifests within a single yaml file correctly", func() {
			multipleManifestsInitial, err := testdata.ReadFile("testdata/multiple-manifests-1-initial.yaml")
			Expect(err).NotTo(HaveOccurred())
			multipleManifestsEdited, err := testdata.ReadFile("testdata/multiple-manifests-2-edited.yaml")
			Expect(err).NotTo(HaveOccurred())
			multipleManifestsNewDefault, err := testdata.ReadFile("testdata/multiple-manifests-3-new-default.yaml")
			Expect(err).NotTo(HaveOccurred())
			multipleManifestsExpectedGenerated, err := testdata.ReadFile("testdata/multiple-manifests-4-expected-generated.yaml")
			Expect(err).NotTo(HaveOccurred())

			content, err := ThreeWayMergeManifest(nil, multipleManifestsInitial, nil, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(content)).To(Equal(string(multipleManifestsInitial)))

			content, err = ThreeWayMergeManifest(multipleManifestsInitial, multipleManifestsInitial, multipleManifestsInitial, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(content)).To(Equal(string(multipleManifestsInitial)))

			// Editing the written manifest and updating the manifest with the same default content should not overwrite anything
			content, err = ThreeWayMergeManifest(multipleManifestsInitial, multipleManifestsInitial, multipleManifestsEdited, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(content)).To(Equal(string(multipleManifestsEdited)))

			// New default manifest changes should be applied, while custom edits should be retained.
			content, err = ThreeWayMergeManifest(multipleManifestsInitial, multipleManifestsNewDefault, multipleManifestsEdited, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(content)).To(Equal(string(multipleManifestsExpectedGenerated)))
		})

		It("should retain the sequence order in a currently written file", func() {
			oldDefault, err := testdata.ReadFile("testdata/order-1-old-default.yaml")
			Expect(err).NotTo(HaveOccurred())
			newDefault, err := testdata.ReadFile("testdata/order-2-new-default.yaml")
			Expect(err).NotTo(HaveOccurred())
			current, err := testdata.ReadFile("testdata/order-3-current.yaml")
			Expect(err).NotTo(HaveOccurred())
			expected, err := testdata.ReadFile("testdata/order-4-expected.yaml")
			Expect(err).NotTo(HaveOccurred())

			content, err := ThreeWayMergeManifest(oldDefault, newDefault, current, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(content)).To(Equal(string(expected)))
		})

		It("should error when invalid YAML content is provided", func() {
			var (
				err error

				emptyYaml   = []byte(``)
				validYaml   = []byte(`a: key`)
				invalidYaml = []byte(`keyWith: colonSuffix:`)
			)

			_, err = ThreeWayMergeManifest(emptyYaml, invalidYaml, emptyYaml, configv1alpha1.MergeModeSilent)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("parsing newDefault file for manifest diff failed"))

			_, err = ThreeWayMergeManifest(invalidYaml, validYaml, validYaml, configv1alpha1.MergeModeSilent)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("parsing oldDefault file for manifest diff failed"))

			_, err = ThreeWayMergeManifest(validYaml, validYaml, invalidYaml, configv1alpha1.MergeModeSilent)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("parsing current file for manifest diff failed"))

			_, err = ThreeWayMergeManifest(validYaml, validYaml, validYaml, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())

			_, err = ThreeWayMergeManifest(emptyYaml, emptyYaml, emptyYaml, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
		})

		Describe("retain a completely replaced manifest content in a glk-managed file", func() {
			It("should keep the data section expanded", func() {
				oldDefault, err := testdata.ReadFile("testdata/replaced-file-1-initial.yaml")
				Expect(err).NotTo(HaveOccurred())
				newDefault, err := testdata.ReadFile("testdata/replaced-file-2-new-default.yaml")
				Expect(err).NotTo(HaveOccurred())
				current, err := testdata.ReadFile("testdata/replaced-file-3-custom.yaml")
				Expect(err).NotTo(HaveOccurred())
				expected, err := testdata.ReadFile("testdata/replaced-file-4-expected-generated.yaml")
				Expect(err).NotTo(HaveOccurred())

				content, err := ThreeWayMergeManifest(oldDefault, newDefault, current, configv1alpha1.MergeModeSilent)
				Expect(err).NotTo(HaveOccurred())
				Expect(string(content)).To(Equal(string(expected)))
			})

			It("should keep the data section collapsed", func() {
				oldDefault, err := testdata.ReadFile("testdata/replaced-file-3-custom.yaml")
				Expect(err).NotTo(HaveOccurred())
				newDefault, err := testdata.ReadFile("testdata/replaced-file-4-expected-generated.yaml")
				Expect(err).NotTo(HaveOccurred())
				current, err := testdata.ReadFile("testdata/replaced-file-1-initial.yaml")
				Expect(err).NotTo(HaveOccurred())
				expected, err := testdata.ReadFile("testdata/replaced-file-2-new-default.yaml")
				Expect(err).NotTo(HaveOccurred())

				content, err := ThreeWayMergeManifest(oldDefault, newDefault, current, configv1alpha1.MergeModeSilent)
				Expect(err).NotTo(HaveOccurred())
				Expect(string(content)).To(Equal(string(expected)))
			})
		})

		It("should handle non-kubernetes YAML manifests without apiVersion/kind/name", func() {
			// Non-kubernetes YAML uses a checksum of sorted top-level keys as the manifest key.
			// Two documents with the same structure should be treated as the same manifest across generations.
			nonK8sYaml := []byte("foo: bar\nbaz: qux\n")

			content, err := ThreeWayMergeManifest(nonK8sYaml, nonK8sYaml, nonK8sYaml, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(content)).To(Equal(string(nonK8sYaml)))

			// A new default changing a value should be reflected while a user modification is retained.
			edited := []byte("foo: user-value\nbaz: qux\n")
			newDefault := []byte("foo: bar\nbaz: updated\n")
			expected := []byte("foo: user-value\nbaz: updated\n")

			content, err = ThreeWayMergeManifest(nonK8sYaml, newDefault, edited, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(content)).To(MatchYAML(string(expected)))
		})

		It("should merge single manifest files regardless different namespace and name", func() {
			oldDefault, err := testdata.ReadFile("testdata/replaced-file-1-initial.yaml")
			Expect(err).NotTo(HaveOccurred())
			newDefault, err := testdata.ReadFile("testdata/replaced-file-4-expected-generated.yaml")
			Expect(err).NotTo(HaveOccurred())
			current, err := testdata.ReadFile("testdata/replaced-file-5-different-name.yaml")
			Expect(err).NotTo(HaveOccurred())
			expected, err := testdata.ReadFile("testdata/replaced-file-6-different-name-merged.yaml")
			Expect(err).NotTo(HaveOccurred())

			content, err := ThreeWayMergeManifest(oldDefault, newDefault, current, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(content)).To(Equal(string(expected)))
		})

		It("should retain user modifications in slices during a three-way-merge", func() {
			oldDefault, err := testdata.ReadFile("testdata/merge-slice-1-default.yaml")
			Expect(err).NotTo(HaveOccurred())
			newDefault, err := testdata.ReadFile("testdata/merge-slice-3-new-default.yaml")
			Expect(err).NotTo(HaveOccurred())
			current, err := testdata.ReadFile("testdata/merge-slice-2-edited.yaml")
			Expect(err).NotTo(HaveOccurred())
			expected, err := testdata.ReadFile("testdata/merge-slice-4-expected-generated.yaml")
			Expect(err).NotTo(HaveOccurred())

			content, err := ThreeWayMergeManifest(oldDefault, newDefault, current, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(content)).To(Equal(string(expected)))
		})
	})

	Describe("#ThreeWayMergeManifest - MergeModeHint", func() {
		It("should annotate a scalar value that the operator overrode and GLK updated, but not when there is no conflict", func() {
			oldDefault := []byte(`
apiVersion: v1
kind: ConfigMap
metadata:
  name: test
data:
  version: v1.0.0
`)
			newDefault := []byte(`
apiVersion: v1
kind: ConfigMap
metadata:
  name: test
data:
  version: v1.1.0
`)
			// Operator pinned to v1.0.5 — conflicts with GLK's new default v1.1.0
			current := []byte(`
apiVersion: v1
kind: ConfigMap
metadata:
  name: test
data:
  version: v1.0.5
`)
			result, err := ThreeWayMergeManifest(oldDefault, newDefault, current, configv1alpha1.MergeModeHint)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(result)).To(ContainSubstring("version: v1.0.5"))
			Expect(string(result)).To(ContainSubstring("# Attention - new default: v1.1.0"))

			// No conflict: operator did not change the value → new default taken silently, no annotation
			result, err = ThreeWayMergeManifest(oldDefault, newDefault, oldDefault, configv1alpha1.MergeModeHint)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(result)).To(ContainSubstring("version: v1.1.0"))
			Expect(string(result)).NotTo(ContainSubstring(GLKDefaultPrefix))
		})
	})

	Describe("#ThreeWayMergeManifest - YAML stream hardening", func() {
		It("should parse manifests hidden behind '--- ' (trailing whitespace) inside a comment section", func() {
			oldDefault := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: app\ndata:\n  version: v1\n")
			newDefault := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: app\ndata:\n  version: v2\n")
			// Trailing space after '---' previously bypassed bytes.Split("\n---\n") and hid the manifest in a comment section.
			current := []byte("# header comment\n--- \napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: app\ndata:\n  version: v1\n")

			result, err := ThreeWayMergeManifest(oldDefault, newDefault, current, configv1alpha1.MergeModeHint)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(result)).To(ContainSubstring("# header comment"))
			Expect(string(result)).To(ContainSubstring("version: v2"))
		})

		It("should split documents on tabs, inline comments, CRLF, and '...' end markers", func() {
			oldDefault := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: first\ndata:\n  k: old1\n---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: second\ndata:\n  k: old2\n")
			newDefault := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: first\ndata:\n  k: new1\n---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: second\ndata:\n  k: new2\n")
			current := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: first\ndata:\n  k: old1\r\n...\r\n--- # second doc\t\r\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: second\ndata:\n  k: old2\r\n")

			result, err := ThreeWayMergeManifest(oldDefault, newDefault, current, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(result)).To(ContainSubstring("k: new1"))
			Expect(string(result)).To(ContainSubstring("k: new2"))
		})

		It("should not split on '---' inside a block scalar", func() {
			doc := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: docs\ndata:\n  readme.md: |\n    # Title\n    ---\n    body\n")
			result, err := ThreeWayMergeManifest(doc, doc, doc, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(result)).To(Equal(string(doc)))
		})

		It("should reject invalid YAML in subsequent documents of a stream", func() {
			input := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: ok\n--- \nbad: yaml: :\n")
			_, err := ThreeWayMergeManifest(nil, input, nil, configv1alpha1.MergeModeSilent)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("parsing newDefault file for manifest diff failed"))
		})

		It("should reject duplicate mapping keys", func() {
			dup := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: dup\ndata:\n  a: 1\n  a: 2\n")
			_, err := ThreeWayMergeManifest(nil, dup, nil, configv1alpha1.MergeModeSilent)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("parsing newDefault file for manifest diff failed"))
		})

		It("should preserve duplicate comment-only sections without silently overwriting", func() {
			input := []byte("---\n# divider\n---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm\n---\n# divider\n")
			result, err := ThreeWayMergeManifest(input, input, input, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(strings.Count(string(result), "# divider")).To(Equal(2))
		})

		It("should drop a document removed from newDefault instead of emitting an empty mapping", func() {
			oldDefault := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: keep\n---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: remove-me\n")
			newDefault := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: keep\n")
			current := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: keep\n---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: remove-me\ndata:\n  custom: val\n")

			result, err := ThreeWayMergeManifest(oldDefault, newDefault, current, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(result)).To(Equal("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: keep\n"))
		})

		It("should merge one-line flow-style YAML manifests", func() {
			oldDefault := []byte("{apiVersion: v1, kind: ConfigMap, metadata: {name: test}, data: {foo: bar, keep: old}}")
			newDefault := []byte("{apiVersion: v1, kind: ConfigMap, metadata: {name: test}, data: {foo: bar, keep: updated, added: yes}}")
			current := []byte("{apiVersion: v1, kind: ConfigMap, metadata: {name: test}, data: {foo: custom, keep: old}}")

			result, err := ThreeWayMergeManifest(oldDefault, newDefault, current, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(result)).To(MatchYAML(`
apiVersion: v1
kind: ConfigMap
metadata:
  name: test
data:
  foo: custom
  keep: updated
  added: yes
`))
		})

		It("should preserve one-line YAML documents on the same line as '---'", func() {
			oldDefault := []byte("--- {apiVersion: v1, kind: ConfigMap, metadata: {name: cm1}, data: {foo: old1}}\n--- {apiVersion: v1, kind: ConfigMap, metadata: {name: cm2}, data: {bar: old2}}")
			newDefault := []byte("--- {apiVersion: v1, kind: ConfigMap, metadata: {name: cm1}, data: {foo: new1}}\n--- {apiVersion: v1, kind: ConfigMap, metadata: {name: cm2}, data: {bar: new2}}")
			current := []byte("--- {apiVersion: v1, kind: ConfigMap, metadata: {name: cm1}, data: {foo: user1}}\n--- {apiVersion: v1, kind: ConfigMap, metadata: {name: cm2}, data: {bar: old2}}")

			result, err := ThreeWayMergeManifest(oldDefault, newDefault, current, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(result)).To(ContainSubstring("name: cm1"))
			Expect(string(result)).To(ContainSubstring("foo: user1"))
			Expect(string(result)).To(ContainSubstring("name: cm2"))
			Expect(string(result)).To(ContainSubstring("bar: new2"))
		})
	})
})
