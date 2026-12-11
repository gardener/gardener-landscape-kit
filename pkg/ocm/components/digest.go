// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package components

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"ocm.software/open-component-model/bindings/go/descriptor/normalisation/algorithms"
	descriptorruntime "ocm.software/open-component-model/bindings/go/descriptor/runtime"
)

// ReferenceDigests collects resolved descriptors and the digests their parents' component references expect,
// so that every referenced component version can be verified against the digest pinned by its parent.
// It is safe for concurrent use.
type ReferenceDigests struct {
	lock        sync.Mutex
	descriptors map[ComponentReference]*descriptorruntime.Descriptor
	expected    map[ComponentReference][]expectedDigest
}

type expectedDigest struct {
	parent ComponentReference
	digest descriptorruntime.Digest
}

// NewReferenceDigests creates an empty ReferenceDigests.
func NewReferenceDigests() *ReferenceDigests {
	return &ReferenceDigests{
		descriptors: map[ComponentReference]*descriptorruntime.Descriptor{},
		expected:    map[ComponentReference][]expectedDigest{},
	}
}

// Add records a resolved descriptor and the digests its component references expect.
// References without a digest, or explicitly excluded from signing, are not recorded.
func (d *ReferenceDigests) Add(descriptor *descriptorruntime.Descriptor) {
	d.lock.Lock()
	defer d.lock.Unlock()

	parent := descriptorToComponentReference(descriptor)
	d.descriptors[parent] = descriptor
	for _, ref := range descriptor.Component.References {
		if !hasDigest(ref.Digest) {
			continue
		}
		cref := ComponentReference(fmt.Sprintf("%s:%s", ref.Component, ref.Version))
		d.expected[cref] = append(d.expected[cref], expectedDigest{parent: parent, digest: ref.Digest})
	}
}

// Verify checks every recorded descriptor against all digests its parents expect.
// Call it after all descriptors were added, as a component may be referenced by several parents.
// If require is set, every component except root must be referenced with a digest by at least one parent.
func (d *ReferenceDigests) Verify(root ComponentReference, require bool) error {
	d.lock.Lock()
	defer d.lock.Unlock()

	var errs []error
	if require {
		for cref := range d.descriptors {
			if cref != root && len(d.expected[cref]) == 0 {
				errs = append(errs, fmt.Errorf("component %s is not referenced with a digest by any parent", cref))
			}
		}
	}
	for cref, digests := range d.expected {
		descriptor, ok := d.descriptors[cref]
		if !ok {
			errs = append(errs, fmt.Errorf("component %s referenced with digest was not resolved", cref))
			continue
		}
		for _, expected := range digests {
			if err := algorithms.Verify(descriptor, expected.digest); err != nil {
				errs = append(errs, fmt.Errorf("component %s does not match the digest expected by %s: %w", cref, expected.parent, err))
			}
		}
	}
	return errors.Join(errs...)
}

func hasDigest(digest descriptorruntime.Digest) bool {
	return digest.Value != "" &&
		!strings.EqualFold(digest.HashAlgorithm, descriptorruntime.NoDigest) &&
		!strings.EqualFold(digest.NormalisationAlgorithm, descriptorruntime.ExcludeFromSignature)
}
