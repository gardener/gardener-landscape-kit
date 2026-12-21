// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package registry

import (
	"testing"

	. "github.com/onsi/gomega"
)

func TestValidateOutputPaths(t *testing.T) {
	t.Run("matches discovery root ignoring case", func(t *testing.T) {
		g := NewWithT(t)
		g.Expect(validateOutputPaths(map[string]string{"garden": "Components"}, "components")).To(
			MatchError(`component "garden" output directory "Components" is reserved for Flux component discovery`))
		g.Expect(validateOutputPaths(map[string]string{"garden": "components"}, "Components")).To(HaveOccurred())
	})
	t.Run("preserves configured paths in conflict errors", func(t *testing.T) {
		g := NewWithT(t)
		g.Expect(validateOutputPaths(map[string]string{"garden": "Custom/Garden", "operator": "custom/GARDEN"}, "")).To(
			MatchError(`components "garden" and "operator" have conflicting target directories "Custom/Garden" and "custom/GARDEN"`))
	})
}
