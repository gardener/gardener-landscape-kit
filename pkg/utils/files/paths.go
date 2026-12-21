// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package files

import (
	"fmt"
	"strings"
)

// ValidateRelativeDirectory checks directory segments and reserved manifest names, optionally rejecting hidden directories.
func ValidateRelativeDirectory(directory string, rejectHidden bool) error {
	for segment := range strings.SplitSeq(directory, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return fmt.Errorf("path %q contains an empty or traversal segment", directory)
		}
		if rejectHidden && strings.HasPrefix(segment, ".") {
			return fmt.Errorf("path %q contains a hidden directory segment", directory)
		}
		if strings.EqualFold(segment, "kustomization.yaml") || strings.EqualFold(segment, "flux-kustomization.yaml") {
			return fmt.Errorf("path %q contains a reserved manifest name", directory)
		}
		for _, r := range segment {
			if !isValidPathRune(r) {
				return fmt.Errorf("path %q contains an invalid character", directory)
			}
		}
	}
	return nil
}

func isValidPathRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-'
}
