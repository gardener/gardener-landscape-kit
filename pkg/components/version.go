// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package components

import (
	"fmt"
	"strings"

	"github.com/Masterminds/semver/v3"
)

type versionRange struct {
	min          *semver.Version
	max          *semver.Version
	maxInclusive bool
}

func (r *versionRange) String() string {
	if r.maxInclusive {
		return fmt.Sprintf("[%s, %s]", r.min, r.max)
	}
	return fmt.Sprintf("[%s, %s)", r.min, r.max)
}

// coreVersion parses a version and discards pre-release and build metadata for comparison.
func coreVersion(raw string) (*semver.Version, error) {
	v, err := semver.NewVersion(raw)
	if err != nil {
		return nil, err
	}
	return semver.New(v.Major(), v.Minor(), v.Patch(), "", ""), nil
}

func (r *ComponentRef) supportedVersions() (versionRange, error) {
	if strings.TrimSpace(r.Name) == "" {
		return versionRange{}, fmt.Errorf("componentRef.name is required")
	}
	if r.MinVersion == "" {
		return versionRange{}, fmt.Errorf("componentRef.minVersion is required")
	}
	minVersion, err := semver.NewVersion(r.MinVersion)
	if err != nil {
		return versionRange{}, fmt.Errorf("invalid componentRef.minVersion %q: %w", r.MinVersion, err)
	}
	if r.MaxVersion != nil && r.MinorVersionOffset != nil {
		return versionRange{}, fmt.Errorf("componentRef.maxVersion and componentRef.minorVersionOffset are mutually exclusive")
	}
	if r.MaxVersion != nil {
		maxVersion, err := semver.NewVersion(*r.MaxVersion)
		if err != nil {
			return versionRange{}, fmt.Errorf("invalid componentRef.maxVersion %q: %w", *r.MaxVersion, err)
		}
		if maxVersion.LessThan(minVersion) {
			return versionRange{}, fmt.Errorf("componentRef.maxVersion must be greater than or equal to minVersion")
		}
		return versionRange{min: minVersion, max: maxVersion, maxInclusive: true}, nil
	}

	offset := DefaultMinorVersionOffset
	if r.MinorVersionOffset != nil {
		offset = *r.MinorVersionOffset
	}
	if offset < 1 {
		return versionRange{}, fmt.Errorf("componentRef.minorVersionOffset must be at least 1")
	}
	if minVersion.Minor() > ^uint64(0)-uint64(offset) {
		return versionRange{}, fmt.Errorf("componentRef.minorVersionOffset overflows the upper minor version")
	}
	return versionRange{
		min: minVersion,
		max: semver.New(minVersion.Major(), minVersion.Minor()+uint64(offset), 0, "", ""),
	}, nil
}

// ValidateVersion checks a component vector version against the supported range.
// Pre-release and build metadata are ignored for both versions and bounds.
// An explicit MaxVersion is inclusive; a derived upper bound is exclusive.
func (r *ComponentRef) ValidateVersion(version string) error {
	supported, err := r.supportedVersions()
	if err != nil {
		return err
	}
	if version == "" {
		return fmt.Errorf("component version is missing; expected %s", supported.String())
	}
	v, err := coreVersion(version)
	if err != nil {
		return fmt.Errorf("invalid component version %q; expected %s: %w", version, supported.String(), err)
	}
	if v.LessThan(supported.min) || v.GreaterThan(supported.max) || (!supported.maxInclusive && v.Equal(supported.max)) {
		return fmt.Errorf("component version %q is outside supported range %s", version, supported.String())
	}
	return nil
}
