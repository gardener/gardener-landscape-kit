// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package migration_test

import (
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/afero"
	"k8s.io/apimachinery/pkg/util/sets"

	. "github.com/gardener/gardener-landscape-kit/pkg/migration"
)

var _ = Describe("State", func() {
	var (
		fs         afero.Afero
		targetPath string
	)

	BeforeEach(func() {
		fs = afero.Afero{Fs: afero.NewMemMapFs()}
		targetPath = "/repo"
	})

	Describe("#ReadState", func() {
		It("should return an empty state when the file does not exist", func() {
			state, err := ReadState(targetPath, fs)
			Expect(err).NotTo(HaveOccurred())
			Expect(state.CompletedMigrations).To(BeEmpty())
		})

		It("should read a written state", func() {
			state := &State{
				CompletedMigrations: []StateEntry{
					{Package: "example.com/pkg/migrations/m1"},
				},
			}
			Expect(WriteState(targetPath, fs, state)).To(Succeed())

			read, err := ReadState(targetPath, fs)
			Expect(err).NotTo(HaveOccurred())
			Expect(read.CompletedMigrations).To(HaveLen(1))
			Expect(read.CompletedMigrations[0].Package).To(Equal("example.com/pkg/migrations/m1"))
		})
	})

	Describe("#MarkCompleted", func() {
		It("should append an entry and persist it", func() {
			state := &State{}
			Expect(MarkCompleted(targetPath, fs, state, "example.com/pkg/migrations/m1")).To(Succeed())
			Expect(state.CompletedMigrations).To(HaveLen(1))
			Expect(state.CompletedMigrations[0].Package).To(Equal("example.com/pkg/migrations/m1"))

			// Verify the file was written.
			read, err := ReadState(targetPath, fs)
			Expect(err).NotTo(HaveOccurred())
			Expect(read.CompletedMigrations).To(HaveLen(1))
		})
	})

	Describe("#RemoveStaleEntries", func() {
		It("should remove entries not in the registered set", func() {
			state := &State{
				CompletedMigrations: []StateEntry{
					{Package: "example.com/migrations/active"},
					{Package: "example.com/migrations/dropped"},
				},
			}
			registered := sets.New(
				"example.com/migrations/active",
			)
			RemoveStaleEntries(state, registered)
			Expect(state.CompletedMigrations).To(HaveLen(1))
			Expect(state.CompletedMigrations[0].Package).To(Equal("example.com/migrations/active"))
		})

		It("should keep all entries when all are registered", func() {
			state := &State{
				CompletedMigrations: []StateEntry{
					{Package: "example.com/migrations/a"},
					{Package: "example.com/migrations/b"},
				},
			}
			registered := sets.New(
				"example.com/migrations/a",
				"example.com/migrations/b",
			)
			RemoveStaleEntries(state, registered)
			Expect(state.CompletedMigrations).To(HaveLen(2))
		})

		It("should produce an empty list when no entries are registered", func() {
			state := &State{
				CompletedMigrations: []StateEntry{
					{Package: "example.com/migrations/a"},
				},
			}
			RemoveStaleEntries(state, sets.New[string]())
			Expect(state.CompletedMigrations).To(BeEmpty())
		})
	})

	Describe("state file path", func() {
		It("should write to .glk/meta/migration-state.yaml", func() {
			state := &State{}
			Expect(WriteState(targetPath, fs, state)).To(Succeed())

			expectedPath := filepath.Join(targetPath, ".glk", "meta", StateFileName)
			exists, err := fs.Exists(expectedPath)
			Expect(err).NotTo(HaveOccurred())
			Expect(exists).To(BeTrue())
		})
	})
})
