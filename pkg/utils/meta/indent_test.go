// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package meta_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/afero"

	configv1alpha1 "github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/files"
	. "github.com/gardener/gardener-landscape-kit/pkg/utils/meta"
)

var _ = Describe("YAML Comment Indentation", func() {
	Describe("comment alignment preservation", func() {
		It("should preserve left-aligned comments across merge round-trips", func() {
			input := []byte("# This is a comment\nkey: value\n# Another comment\n")

			result, err := ThreeWayMergeManifest(nil, input, nil, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(result)).To(Equal(string(input)))
		})

		It("should handle empty content", func() {
			result, err := ThreeWayMergeManifest(nil, []byte(""), nil, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(result).To(BeEmpty())
		})

		It("should handle preprocessing-1 testdata as expected", func() {
			input, err := testdata.ReadFile("testdata/preprocessing-1-input.yaml")
			Expect(err).ToNot(HaveOccurred())
			expected, err := testdata.ReadFile("testdata/preprocessing-1-expected.yaml")
			Expect(err).ToNot(HaveOccurred())

			result, err := ThreeWayMergeManifest(nil, input, nil, configv1alpha1.MergeModeSilent)
			Expect(err).ToNot(HaveOccurred())
			Expect(string(result)).To(Equal(string(expected)))
		})

		Context("Integration with WriteObjectsToFilesystem", func() {
			var fs afero.Afero

			BeforeEach(func() {
				fs = afero.Afero{Fs: afero.NewMemMapFs()}
			})

			It("should handle preprocessing-1 testdata as expected", func() {
				testFile, err := testdata.ReadFile("testdata/preprocessing-1-input.yaml")
				Expect(err).ToNot(HaveOccurred())
				testFileExpect, err := testdata.ReadFile("testdata/preprocessing-1-expected.yaml")
				Expect(err).ToNot(HaveOccurred())

				Expect(fs.WriteFile("/landscape/manifest/test.yaml", testFile, 0600)).To(Succeed())
				Expect(files.WriteObjectsToFilesystem(map[string][]byte{"test.yaml": {}}, "/landscape", "manifest", fs, configv1alpha1.MergeModeSilent)).To(Succeed())

				content, err := fs.ReadFile("/landscape/manifest/test.yaml")
				Expect(err).ToNot(HaveOccurred())
				Expect(string(content)).To(Equal(string(testFileExpect)))
			})

			It("should handle preprocessing-2 testdata with multiple manifests as expected", func() {
				testFile, err := testdata.ReadFile("testdata/preprocessing-2-input.yaml")
				Expect(err).ToNot(HaveOccurred())
				testFileExpect, err := testdata.ReadFile("testdata/preprocessing-2-expected.yaml")
				Expect(err).ToNot(HaveOccurred())

				Expect(fs.WriteFile("/landscape/manifest/test.yaml", testFile, 0600)).To(Succeed())
				Expect(files.WriteObjectsToFilesystem(map[string][]byte{"test.yaml": {}}, "/landscape", "manifest", fs, configv1alpha1.MergeModeSilent)).To(Succeed())

				content, err := fs.ReadFile("/landscape/manifest/test.yaml")
				Expect(err).ToNot(HaveOccurred())
				Expect(string(content)).To(Equal(string(testFileExpect)))
			})

			It("should preserve comment indentation between sequence items", func() {
				gardenTemplate, err := testdata.ReadFile("testdata/garden-template-input.yaml")
				Expect(err).ToNot(HaveOccurred())

				// First generate: no existing files on disk
				Expect(files.WriteObjectsToFilesystem(map[string][]byte{"garden.yaml": gardenTemplate}, "/landscape", "components/garden", fs, configv1alpha1.MergeModeSilent)).To(Succeed())

				content, err := fs.ReadFile("/landscape/components/garden/garden.yaml")
				Expect(err).ToNot(HaveOccurred())
				Expect(string(content)).To(And(
					ContainSubstring("          # User group used by Gardenlet"),
					ContainSubstring("            # a comment at apiGroup"),
					MatchRegexp(`(?m)^\s{10}# this should be unindented by one level$`),
					MatchRegexp(`(?m)^\s{12}# this should also be unindented by one level$`),
				), "first generate")

				// Second generate: oldDefault and current exist from first run
				Expect(files.WriteObjectsToFilesystem(map[string][]byte{"garden.yaml": gardenTemplate}, "/landscape", "components/garden", fs, configv1alpha1.MergeModeSilent)).To(Succeed())

				content, err = fs.ReadFile("/landscape/components/garden/garden.yaml")
				Expect(err).ToNot(HaveOccurred())
				Expect(string(content)).To(And(
					ContainSubstring("          # User group used by Gardenlet"),
					ContainSubstring("            # a comment at apiGroup"),
					MatchRegexp(`(?m)^\s{10}# this should be unindented by one level$`),
					MatchRegexp(`(?m)^\s{12}# this should also be unindented by one level$`),
				), "second generate")
			})
		})
	})

	Describe("in-band marker & block scalar hardening", func() {
		It("should not corrupt '#' lines inside ConfigMap block scalars", func() {
			script := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: scripts\ndata:\n  run.sh: |\n    #!/bin/bash\n    # top comment\n    if true; then\n      # indented comment\n      echo hi\n    fi\n")

			result, err := ThreeWayMergeManifest(script, script, script, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(result)).To(Equal(string(script)))
		})

		It("should not leak markers into quoted scalars containing '#' lines", func() {
			// Trailing space on a line forces yaml.Encoder to double-quote the scalar.
			input := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: quoted\ndata:\n  note: |\n    # comment with trailing space \n")

			result, err := ThreeWayMergeManifest(nil, input, nil, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(result)).NotTo(ContainSubstring("###LEVEL="))
			Expect(string(result)).To(ContainSubstring("# comment with trailing space "))
		})

		It("should treat literal '###LEVEL=' text in comments and inline comments as harmless text", func() {
			oldDefault := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: test\ndata:\n  ###LEVEL=0standalone: not-yaml\n  version: v1 # old\n")
			newDefault := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: test\ndata:\n  ###LEVEL=0standalone: not-yaml\n  version: v1 ###LEVEL=0injected: true\n")
			current := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: test\ndata:\n  ###LEVEL=0standalone: not-yaml\n  version: v1 # user\n")

			result, err := ThreeWayMergeManifest(oldDefault, newDefault, current, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			// Output must remain valid YAML and must never uncomment 'injected: true' or 'standalone: not-yaml'.
			Expect(string(result)).NotTo(MatchRegexp(`(?m)^0?injected:`))
			Expect(string(result)).NotTo(MatchRegexp(`(?m)^0?standalone:`))

			// Verify idempotency / no wedge on subsequent run.
			_, err = ThreeWayMergeManifest(newDefault, newDefault, result, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
		})

		It("should not leak comment sentinels after block scalars inside list items", func() {
			input := []byte(
				"# top comment\n" +
					"items:\n" +
					"- object : |\n" +
					"     # comment\n" +
					"     foo: bar\n" +
					"  # sibling comment\n" +
					"  other: value\n" +
					"- |\n" +
					"  # direct block scalar item\n" +
					"  baz: qux\n" +
					"# trailing comment\n",
			)

			result, err := ThreeWayMergeManifest(nil, input, nil, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(result)).NotTo(MatchRegexp(`#[0-9a-f]{32}:\d+:#`))
			Expect(string(result)).To(ContainSubstring("  # sibling comment\n  other: value\n"))
			Expect(string(result)).To(ContainSubstring("    # comment\n    foo: bar\n"))
			Expect(string(result)).To(ContainSubstring("# trailing comment\n"))

			// Verify idempotency on subsequent round-trip.
			second, err := ThreeWayMergeManifest(result, result, result, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(second)).To(Equal(string(result)))
		})

		It("should handle block scalars with explicit indentation indicators in list items", func() {
			input := []byte(
				"# top comment\n" +
					"items:\n" +
					"- object: |2\n" +
					"      # deeply indented first line\n" +
					"    # still inside block scalar\n" +
					"  # sibling comment outside block scalar\n" +
					"  other: value\n",
			)

			result, err := ThreeWayMergeManifest(nil, input, nil, configv1alpha1.MergeModeSilent)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(result)).NotTo(MatchRegexp(`#[0-9a-f]{32}:\d+:#`))
			Expect(string(result)).To(ContainSubstring("  # sibling comment outside block scalar\n  other: value\n"))
		})
	})
})
