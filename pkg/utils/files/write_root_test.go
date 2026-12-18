// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package files_test

import (
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/afero"

	configv1alpha1 "github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	. "github.com/gardener/gardener-landscape-kit/pkg/utils/files"
)

var _ = Describe("Generation write boundary", func() {
	It("confines in-memory writes, including sibling-prefix and traversal paths", func() {
		fs := WithWriteRoot(afero.Afero{Fs: afero.NewMemMapFs()}, "/repo")
		Expect(fs.MkdirAll("/repo/content", 0700)).To(Succeed())
		Expect(fs.WriteFile("/repo/content/manifest.yaml", []byte("kind: ConfigMap"), 0600)).To(Succeed())
		for _, filename := range []string{"/outside/manifest.yaml", "/repo-other/manifest.yaml", "/repo/../outside/manifest.yaml"} {
			Expect(fs.WriteFile(filename, []byte("unexpected"), 0600)).To(MatchError(ContainSubstring("must remain within repository root")))
		}
	})

	It("supports relative repository roots without changing filesystem path semantics", func() {
		fs := WithWriteRoot(afero.Afero{Fs: afero.NewMemMapFs()}, "repo")
		Expect(fs.MkdirAll("repo/content", 0700)).To(Succeed())
		Expect(fs.WriteFile("repo/content/manifest.yaml", []byte("kind: ConfigMap"), 0600)).To(Succeed())
		Expect(fs.WriteFile("outside.yaml", []byte("unexpected"), 0600)).To(HaveOccurred())
	})

	DescribeTable("rejects output and snapshot symlinks on disk", func(relative string, dangling, internal bool) {
		sandbox := GinkgoT().TempDir()
		repo := filepath.Join(sandbox, "repo")
		destination := filepath.Join(sandbox, "outside")
		if internal {
			destination = filepath.Join(repo, "other")
		}
		if !dangling {
			Expect(os.MkdirAll(destination, 0700)).To(Succeed())
		}
		link := filepath.Join(repo, relative)
		Expect(os.MkdirAll(filepath.Dir(link), 0700)).To(Succeed())
		Expect(os.Symlink(destination, link)).To(Succeed())
		fs := WithWriteRoot(afero.Afero{Fs: afero.NewOsFs()}, repo)
		Expect(fs.WriteFile(filepath.Join(link, "manifest.yaml"), []byte("unexpected"), 0600)).To(MatchError(ContainSubstring("contains symlink")))
		Expect(fs.MkdirAll(filepath.Join(link, "nested"), 0700)).To(MatchError(ContainSubstring("contains symlink")))
		_, err := os.Stat(filepath.Join(destination, "manifest.yaml"))
		Expect(os.IsNotExist(err)).To(BeTrue())
	},
		Entry("output ancestor", "content/custom", false, false),
		Entry("dangling ancestor", "content/custom", true, false),
		Entry("internal alias bypassing collision checks", "content/custom", false, true),
		Entry("snapshot directory", "content/.glk", false, false),
		Entry("GitHub workflows", ".github", false, false),
	)

	It("rejects a symlink at the destination file itself", func() {
		sandbox := GinkgoT().TempDir()
		repo := filepath.Join(sandbox, "repo")
		outside := filepath.Join(sandbox, "outside.yaml")
		Expect(os.MkdirAll(repo, 0700)).To(Succeed())
		Expect(os.WriteFile(outside, []byte("unchanged"), 0600)).To(Succeed())
		Expect(os.Symlink(outside, filepath.Join(repo, "manifest.yaml"))).To(Succeed())
		fs := WithWriteRoot(afero.Afero{Fs: afero.NewOsFs()}, repo)
		Expect(fs.WriteFile(filepath.Join(repo, "manifest.yaml"), []byte("unexpected"), 0600)).To(MatchError(ContainSubstring("contains symlink")))
		contents, err := os.ReadFile(outside)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(contents)).To(Equal("unchanged"))
	})

	It("preflights an entire batch before creating files or reading symlinked destinations", func() {
		sandbox := GinkgoT().TempDir()
		repo := filepath.Join(sandbox, "repo")
		outside := filepath.Join(sandbox, "outside.yaml")
		Expect(os.MkdirAll(repo, 0700)).To(Succeed())
		Expect(os.WriteFile(outside, []byte("unchanged"), 0600)).To(Succeed())
		Expect(os.Symlink(outside, filepath.Join(repo, "b.yaml"))).To(Succeed())
		fs := WithWriteRoot(afero.Afero{Fs: afero.NewOsFs()}, repo)
		Expect(WriteObjectsToFilesystem(map[string][]byte{
			"a.yaml": []byte("kind: ConfigMap"), "b.yaml": []byte("kind: ConfigMap"),
		}, repo, ".", fs, configv1alpha1.MergeModeSilent)).To(MatchError(ContainSubstring("contains symlink")))
		Expect(fs.Exists(filepath.Join(repo, "a.yaml"))).To(BeFalse())
		Expect(fs.Exists(filepath.Join(repo, ".glk"))).To(BeFalse())
	})

	It("allows reads through a mounted base symlink and normal on-disk generation", func() {
		sandbox := GinkgoT().TempDir()
		repo := filepath.Join(sandbox, "repo")
		base := filepath.Join(sandbox, "base")
		Expect(os.MkdirAll(repo, 0700)).To(Succeed())
		Expect(os.MkdirAll(base, 0700)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(base, "components.yaml"), []byte("components: []"), 0600)).To(Succeed())
		Expect(os.Symlink(base, filepath.Join(repo, "base"))).To(Succeed())
		fs := WithWriteRoot(afero.Afero{Fs: afero.NewOsFs()}, repo)
		contents, err := fs.ReadFile(filepath.Join(repo, "base/components.yaml"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(contents)).To(Equal("components: []"))
		Expect(WriteObjectsToFilesystem(map[string][]byte{"manifest.yaml": []byte("kind: ConfigMap\n")},
			filepath.Join(repo, "landscape"), "custom", fs, configv1alpha1.MergeModeSilent)).To(Succeed())
		Expect(fs.Exists(filepath.Join(repo, "landscape/.glk/defaults/custom/manifest.yaml"))).To(BeTrue())
	})
})
