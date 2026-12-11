// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package files

import (
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/afero"
)

var _ = Describe("Rooted on-disk writes", func() {
	It("cannot escape if an output directory is replaced by a symlink after validation", func() {
		sandbox := GinkgoT().TempDir()
		repo := filepath.Join(sandbox, "repo")
		directory := filepath.Join(repo, "output")
		outside := filepath.Join(sandbox, "outside")
		Expect(os.MkdirAll(directory, 0700)).To(Succeed())
		Expect(os.MkdirAll(outside, 0700)).To(Succeed())
		fs := &writeRootFS{Fs: afero.NewOsFs(), root: repo}
		err := fs.write(filepath.Join(directory, "manifest.yaml"), func() error {
			Fail("on-disk writes must use os.Root")
			return nil
		}, func(root *os.Root, relative string) error {
			// Replace the already-validated ancestor immediately before the rooted open.
			Expect(os.Rename(directory, directory+"-old")).To(Succeed())
			Expect(os.Symlink(outside, directory)).To(Succeed())
			file, err := root.OpenFile(relative, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
			if file != nil {
				Expect(file.Close()).To(Succeed())
			}
			return err
		})
		Expect(err).To(HaveOccurred())
		entries, err := os.ReadDir(outside)
		Expect(err).NotTo(HaveOccurred())
		Expect(entries).To(BeEmpty())
	})
})
