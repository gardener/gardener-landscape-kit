// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package components_test

import (
	"io/fs"
	"os"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"sigs.k8s.io/yaml"

	"github.com/gardener/gardener-landscape-kit/pkg/utils/files"
)

var _ = Describe("Landscape template path hardening", func() {
	DescribeTable("keeps untrusted paths literal without injecting YAML fields or resources", func(directory string) {
		checked := 0
		Expect(fs.WalkDir(os.DirFS("."), ".", func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.Contains(name, "/templates/landscape/") || !strings.HasSuffix(name, ".yaml") {
				return nil
			}
			content, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			for _, variable := range []string{"relativePathToBaseComponent", "landscapeComponentPath", "components_path"} {
				if !strings.Contains(string(content), "."+variable) {
					continue
				}
				By(name + " (" + variable + ")")
				vars := map[string]any{"sourceKind": "GitRepository", variable: "safe"}
				baseline, _, err := files.RenderTemplate(content, name, vars)
				Expect(err).NotTo(HaveOccurred())
				var expected map[string]any
				Expect(yaml.UnmarshalStrict(baseline, &expected)).To(Succeed())
				if variable == "relativePathToBaseComponent" {
					resources := expected["resources"].([]any)
					Expect(resources[0]).To(Equal("safe"))
					resources[0] = directory
				} else {
					expected["spec"].(map[string]any)["path"] = directory
				}

				vars[variable] = directory
				rendered, _, err := files.RenderTemplate(content, name, vars)
				Expect(err).NotTo(HaveOccurred())
				var actual map[string]any
				Expect(yaml.UnmarshalStrict(rendered, &actual)).To(Succeed())
				Expect(actual).To(Equal(expected))
				checked++
			}
			return nil
		})).To(Succeed())
		Expect(checked).To(BeNumerically(">", 0), "must exercise the checked-in templates")
	},
		Entry("additional out-of-tree resource", "base\n- /outside.yaml\n#"),
		Entry("additional YAML fields", "base\nconfigMapGenerator:\n- name: injected\n  files: [/outside.yaml]\n#"),
		Entry("quotes, backslashes, comments and document separators", "base \"quoted\" \\path # comment\r\n---\nkind: Secret\n"),
	)
})
