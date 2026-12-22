// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package components

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"ocm.software/open-component-model/bindings/go/descriptor/normalisation/algorithms"
	descriptorruntime "ocm.software/open-component-model/bindings/go/descriptor/runtime"
)

var _ = Describe("ReferenceDigests", func() {
	var (
		child  *descriptorruntime.Descriptor
		digest descriptorruntime.Digest

		parentWith = func(d descriptorruntime.Digest) *descriptorruntime.Descriptor {
			p := &descriptorruntime.Descriptor{}
			p.Component.Name = "example.com/parent"
			p.Component.Version = "v1.0.0"
			ref := descriptorruntime.Reference{
				Component: "example.com/child",
				Digest:    d,
				Name:      "child",
				Version:   "v1.0.0",
			}
			p.Component.References = []descriptorruntime.Reference{ref}
			return p
		}
	)

	BeforeEach(func() {
		child = &descriptorruntime.Descriptor{}
		child.Component.Name = "example.com/child"
		child.Component.Version = "v1.0.0"
		child.Component.Provider.Name = "example"
		d, err := algorithms.Digest(child, algorithms.Default, "SHA-256")
		Expect(err).NotTo(HaveOccurred())
		digest = *d
	})

	It("should accept a child matching the expected digest", func() {
		rd := NewReferenceDigests()
		rd.Add(parentWith(digest))
		rd.Add(child)
		Expect(rd.Verify("", false)).To(Succeed())
	})

	It("should reject a tampered child", func() {
		rd := NewReferenceDigests()
		rd.Add(parentWith(digest))
		child.Component.Provider.Name = "attacker"
		rd.Add(child)
		Expect(rd.Verify("", false)).To(MatchError(ContainSubstring("does not match the digest expected by example.com/parent:v1.0.0")))
	})

	It("should skip references without digest", func() {
		rd := NewReferenceDigests()
		rd.Add(parentWith(descriptorruntime.Digest{}))
		rd.Add(parentWith(*descriptorruntime.NewExcludeFromSignatureDigest()))
		child.Component.Provider.Name = "attacker"
		rd.Add(child)
		Expect(rd.Verify("", false)).To(Succeed())
	})

	It("should require digests for all components except root", func() {
		rd := NewReferenceDigests()
		rd.Add(parentWith(descriptorruntime.Digest{}))
		rd.Add(child)
		Expect(rd.Verify("example.com/parent:v1.0.0", true)).To(MatchError(ContainSubstring("component example.com/child:v1.0.0 is not referenced with a digest")))

		rd = NewReferenceDigests()
		rd.Add(parentWith(digest))
		rd.Add(child)
		Expect(rd.Verify("example.com/parent:v1.0.0", true)).To(Succeed())
		Expect(rd.Statistics()).To(Equal(DigestStatistics{Components: 1, References: 1, ReferencesWithDigest: 1}))
	})

	It("should count components and references without digest", func() {
		rd := NewReferenceDigests()
		rd.Add(parentWith(descriptorruntime.Digest{}))
		rd.Add(child)
		Expect(rd.Verify("example.com/parent:v1.0.0", false)).To(Succeed())
		Expect(rd.Statistics()).To(Equal(DigestStatistics{Components: 1, ComponentsWithoutDigest: 1, References: 1}))
	})
})
