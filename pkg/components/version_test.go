// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package components_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/gardener/gardener-landscape-kit/pkg/components"
)

var _ = Describe("Component version constraints", func() {
	DescribeTable("validates metadata when loading YAML", func(ref, expectedError string) {
		_, err := components.NewMetadata([]byte("name: example\n" + ref))
		if expectedError == "" {
			Expect(err).NotTo(HaveOccurred())
		} else {
			Expect(err).To(MatchError(ContainSubstring(expectedError)))
		}
	},
		Entry("no reference", "", ""),
		Entry("minimum only", "componentRef: {name: upstream, minVersion: v1.2.3}", ""),
		Entry("explicit maximum", "componentRef: {name: upstream, minVersion: v1.2.3, maxVersion: v1.4.0}", ""),
		Entry("custom offset", "componentRef: {name: upstream, minVersion: v1.2.3, minorVersionOffset: 1}", ""),
		Entry("missing name", "componentRef: {minVersion: v1.2.3}", "componentRef.name is required"),
		Entry("blank name", "componentRef: {name: ' ', minVersion: v1.2.3}", "componentRef.name is required"),
		Entry("missing minimum", "componentRef: {name: upstream}", "componentRef.minVersion is required"),
		Entry("invalid minimum", "componentRef: {name: upstream, minVersion: latest}", "invalid componentRef.minVersion"),
		Entry("invalid maximum", "componentRef: {name: upstream, minVersion: v1.2.3, maxVersion: latest}", "invalid componentRef.maxVersion"),
		Entry("empty maximum", "componentRef: {name: upstream, minVersion: v1.2.3, maxVersion: ''}", "invalid componentRef.maxVersion"),
		Entry("reversed range", "componentRef: {name: upstream, minVersion: v1.2.3, maxVersion: v1.2.2}", "maxVersion must be greater than or equal to minVersion"),
		Entry("conflicting bounds", "componentRef: {name: upstream, minVersion: v1.2.3, maxVersion: v1.4.0, minorVersionOffset: 2}", "mutually exclusive"),
		Entry("zero offset", "componentRef: {name: upstream, minVersion: v1.2.3, minorVersionOffset: 0}", "minorVersionOffset must be at least 1"),
		Entry("negative offset", "componentRef: {name: upstream, minVersion: v1.2.3, minorVersionOffset: -1}", "minorVersionOffset must be at least 1"),
		Entry("overflow", "componentRef: {name: upstream, minVersion: v1.18446744073709551615.0}", "overflows"),
		Entry("legacy string reference", "componentRef: upstream", "cannot unmarshal string"),
	)

	DescribeTable("checks the supported version range", func(minVersion string, maxVersion *string, offset *int32, version, expectedError string) {
		ref := &components.ComponentRef{Name: "upstream", MinVersion: minVersion, MaxVersion: maxVersion, MinorVersionOffset: offset}
		err := ref.ValidateVersion(version)
		if expectedError == "" {
			Expect(err).NotTo(HaveOccurred())
		} else {
			Expect(err).To(MatchError(ContainSubstring(expectedError)))
		}
	},
		Entry("minimum inclusive", "v1.2.3", nil, nil, "v1.2.3", ""),
		Entry("below minimum patch", "v1.2.3", nil, nil, "v1.2.2", "[1.2.3, 1.5.0)"),
		Entry("patch update", "v1.2.3", nil, nil, "v1.2.4", ""),
		Entry("last supported minor", "v1.2.3", nil, nil, "v1.4.999", ""),
		Entry("exclusive default upper bound", "v1.2.3", nil, nil, "v1.5.0", "[1.2.3, 1.5.0)"),
		Entry("next major", "v1.2.3", nil, nil, "v2.0.0", "outside supported range"),
		Entry("previous major", "v1.2.3", nil, nil, "v0.99.0", "outside supported range"),
		Entry("minor arithmetic does not roll major", "v1.99.0", nil, nil, "v1.101.4", ""),
		Entry("offset one accepts patches", "v1.2.3", nil, new(int32(1)), "v1.2.99", ""),
		Entry("offset one rejects next minor", "v1.2.3", nil, new(int32(1)), "v1.3.0", "[1.2.3, 1.3.0)"),
		Entry("offset five accepts last minor", "v1.2.3", nil, new(int32(5)), "v1.6.99", ""),
		Entry("offset five rejects upper bound", "v1.2.3", nil, new(int32(5)), "v1.7.0", "[1.2.3, 1.7.0)"),
		Entry("explicit maximum inclusive", "v1.2.3", new("v1.4.5"), nil, "v1.4.5", ""),
		Entry("above explicit maximum patch", "v1.2.3", new("v1.4.5"), nil, "v1.4.6", "[1.2.3, 1.4.5]"),
		Entry("explicit maximum overrides default window", "v1.2.3", new("v1.8.0"), nil, "v1.7.0", ""),
		Entry("exact pin", "v1.2.3", new("v1.2.3"), nil, "1.2.3", ""),
		Entry("exact pin rejects patch", "v1.2.3", new("v1.2.3"), nil, "1.2.4", "outside supported range"),
		Entry("development version at lower bound", "v0.10.0", nil, nil, "v0.10.0-dev", ""),
		Entry("prerelease at exclusive upper bound", "v1.156.0", nil, nil, "v1.159.0-rc.1", "outside supported range"),
		Entry("prerelease within range", "v1.2.3", nil, nil, "v1.3.0-dev+build", ""),
		Entry("missing version", "v1.2.3", nil, nil, "", "component version is missing; expected [1.2.3, 1.5.0)"),
		Entry("invalid version", "v1.2.3", nil, nil, "latest", "invalid component version"),
		Entry("digest-only version", "v1.2.3", nil, nil, "sha256:abcdef", "invalid component version"),
		Entry("directly constructed invalid reference", "", nil, nil, "v1.2.3", "minVersion is required"),
	)
})
