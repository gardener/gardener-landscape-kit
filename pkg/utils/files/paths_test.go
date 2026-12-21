// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package files_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/gardener/gardener-landscape-kit/pkg/utils/files"
)

var _ = Describe("ValidateRelativeDirectory", func() {
	DescribeTable("rejects reserved manifest names regardless of hidden directory policy", func(directory string) {
		for _, rejectHidden := range []bool{true, false} {
			Expect(files.ValidateRelativeDirectory(directory, rejectHidden)).To(MatchError(ContainSubstring("reserved manifest name")))
		}
	},
		Entry("Kustomize manifest", "kustomization.yaml"),
		Entry("nested Kustomize manifest", "custom/kustomization.yaml/garden"),
		Entry("mixed-case Kustomize manifest", "custom/Kustomization.YAML"),
		Entry("Flux manifest", "flux-kustomization.yaml"),
		Entry("nested Flux manifest", "custom/flux-kustomization.yaml/garden"),
		Entry("mixed-case Flux manifest", "custom/Flux-Kustomization.YAML"),
	)

	DescribeTable("allows names that only resemble reserved manifests", func(directory string) {
		Expect(files.ValidateRelativeDirectory(directory, true)).To(Succeed())
	},
		Entry("Kustomize prefix", "custom/kustomization.yaml-other"),
		Entry("Flux prefix", "custom/flux-kustomization.yaml-other"),
	)
})
