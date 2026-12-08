// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package flux_test

import (
	"os"
	"os/exec"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"sigs.k8s.io/yaml"

	"github.com/gardener/gardener-landscape-kit/pkg/utils/files"
)

var _ = Describe("Flux template regeneration", func() {
	It("keeps the generated sync Kustomization consistent and quotes paths when rendering", func() {
		bash, err := exec.LookPath("bash")
		if err != nil {
			Skip("Flux template generation requires bash")
		}
		// Representative output of `flux create kustomization ... --path '{{ .flux_path }}' --export`.
		const exported = `---
apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: flux-system
  namespace: flux-system
spec:
  interval: 10m0s
  path: ./{{ .flux_path }}
  prune: false
  sourceRef:
    kind: GitRepository
    name: flux-system
`
		command := exec.Command(bash, "../../../hack/flux/flux-kustomization-template.sh")
		command.Stdin = strings.NewReader(exported)
		generated, err := command.Output()
		Expect(err).NotTo(HaveOccurred())
		checkedIn, err := os.ReadFile("templates/landscape/flux-system/gotk-sync.yaml")
		Expect(err).NotTo(HaveOccurred())
		Expect(string(checkedIn)).To(HaveSuffix(string(generated)))
		for _, directory := range []string{
			`landscape #blue: "primary"/flux`,
			"landscape\n  kubeConfig:\n    secretRef:\n      name: injected\n#",
			"landscape\r\n---\nkind: Secret\n",
		} {
			rendered, _, err := files.RenderTemplate(generated, "gotk-sync.yaml", map[string]any{
				"flux_path": directory, "sourceKind": "GitRepository",
			})
			Expect(err).NotTo(HaveOccurred())
			var manifest struct {
				Spec struct {
					Path string `json:"path"`
				} `json:"spec"`
			}
			Expect(yaml.Unmarshal(rendered, &manifest)).To(Succeed())
			Expect(manifest.Spec.Path).To(Equal("./" + directory))
		}
	})
})
