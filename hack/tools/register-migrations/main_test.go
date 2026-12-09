// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	. "github.com/gardener/gardener-landscape-kit/hack/tools/register-migrations"
)

// generatorBin is the path to the compiled generator binary, shared across tests in a run.
// It is initialised by BeforeSuite so t.TempDir() lifetime is not an issue.
var (
	generatorBin string
	generatorDir string
)

var _ = BeforeSuite(func() {
	var err error
	generatorDir, err = os.MkdirTemp("", "register-migrations-test-*")
	Expect(err).NotTo(HaveOccurred())

	generatorBin = filepath.Join(generatorDir, "register-migrations")
	cmd := exec.Command("go", "build", "-o", generatorBin, ".")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	Expect(err).NotTo(HaveOccurred(), "failed to build generator: %s", string(out))
})

var _ = AfterSuite(func() {
	if generatorDir != "" {
		os.RemoveAll(generatorDir)
	}
})

// scaffold writes meta.yaml files and the minimal directory structure the generator expects.
func scaffold(repoRoot string, files map[string]string) {
	GinkgoHelper()
	for rel, content := range files {
		full := filepath.Join(repoRoot, rel)
		Expect(os.MkdirAll(filepath.Dir(full), 0755)).To(Succeed())
		Expect(os.WriteFile(full, []byte(content), 0644)).To(Succeed())
	}
	// The generator writes to pkg/registry/; ensure the directory exists.
	Expect(os.MkdirAll(filepath.Join(repoRoot, "pkg", "registry"), 0755)).To(Succeed())
}

func runGenerator(repoRoot string) (stdout, stderr string, err error) {
	GinkgoHelper()
	cmd := exec.Command(generatorBin, repoRoot)
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	return outBuf.String(), errBuf.String(), err
}

var _ = Describe("Main", func() {
	Describe("#PackageAlias", func() {
		It("builds alias from component name and last path segment", func() {
			seen := map[string]int{}
			alias := PackageAlias("garden", "github.com/example/garden/migrations/rename-field", seen)
			Expect(alias).To(Equal("garden_rename_field"))
		})

		It("sanitises hyphens in component name and segment", func() {
			seen := map[string]int{}
			alias := PackageAlias("my-comp", "github.com/example/migrations/my-step", seen)
			Expect(alias).To(Equal("my_comp_my_step"))
		})

		It("produces different aliases for two components sharing the same last segment", func() {
			seen := map[string]int{}
			a1 := PackageAlias("comp1", "github.com/example/comp1/migrations/example", seen)
			a2 := PackageAlias("comp2", "github.com/example/comp2/migrations/example", seen)
			Expect(a1).To(Equal("comp1_example"))
			Expect(a2).To(Equal("comp2_example"))
			Expect(a1).NotTo(Equal(a2))
		})

		It("adds a numeric suffix when the same component has two packages with the same last segment", func() {
			seen := map[string]int{}
			a1 := PackageAlias("garden", "github.com/example/migrations/step1/example", seen)
			a2 := PackageAlias("garden", "github.com/example/migrations/step2/example", seen)
			Expect(a1).To(Equal("garden_example"))
			Expect(a2).NotTo(Equal(a1))
			Expect(a2).To(HaveSuffix("2"))
		})
	})

	Describe("#BuildTemplateData", func() {
		It("returns empty slices for nil input", func() {
			data := BuildTemplateData(nil)
			Expect(data.Packages).To(BeEmpty())
			Expect(data.Registrations).To(BeEmpty())
		})

		It("produces one package entry and one registration for a single input", func() {
			regs := []Registration{
				{ComponentName: "garden", Package: "example.com/migrations/m1", MinVersion: "1.0.0", MaxVersion: "2.0.0", Alias: "garden_m1"},
			}
			data := BuildTemplateData(regs)
			Expect(data.Packages).To(HaveLen(1))
			Expect(data.Packages[0].Alias).To(Equal("garden_m1"))
			Expect(data.Packages[0].Path).To(Equal("example.com/migrations/m1"))
			Expect(data.Registrations).To(HaveLen(1))
			Expect(data.Registrations[0].Alias).To(Equal("garden_m1"))
		})
	})

})

var _ = Describe("generator (integration)", func() {
	It("generates a valid file with MigrationRegistrations for an empty component tree", func() {
		dir := GinkgoT().TempDir()
		scaffold(dir, map[string]string{
			"pkg/components/.keep": "",
		})
		_, stderr, err := runGenerator(dir)
		Expect(err).NotTo(HaveOccurred(), "stderr: %s", stderr)

		out := filepath.Join(dir, "pkg", "registry", "zz_generated_migrations.go")
		content, err := os.ReadFile(out)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(content)).To(ContainSubstring("MigrationRegistrations"))
		Expect(string(content)).To(ContainSubstring("[]migration.Registration{}"))
	})

	It("fails with a clear error when the same package is registered twice", func() {
		dir := GinkgoT().TempDir()
		scaffold(dir, map[string]string{
			"pkg/components/mycomp/meta.yaml": `name: mycomp
migrations:
  - minVersion: "1.0.0"
    maxVersion: "2.0.0"
    package: example.com/migrations/m1
  - minVersion: "1.0.0"
    maxVersion: "2.0.0"
    package: example.com/migrations/m1
`,
		})
		_, stderr, err := runGenerator(dir)
		Expect(err).To(HaveOccurred())
		Expect(stderr).To(ContainSubstring("example.com/migrations/m1"))
	})

	It("fails with a clear error when the package field is missing", func() {
		dir := GinkgoT().TempDir()
		scaffold(dir, map[string]string{
			"pkg/components/mycomp/meta.yaml": `name: mycomp
migrations:
  - minVersion: "1.0.0"
    maxVersion: "2.0.0"
`,
		})
		_, stderr, err := runGenerator(dir)
		Expect(err).To(HaveOccurred())
		Expect(stderr).To(ContainSubstring("package"))
	})

	It("fails with a clear error when version fields are missing", func() {
		dir := GinkgoT().TempDir()
		scaffold(dir, map[string]string{
			"pkg/components/mycomp/meta.yaml": `name: mycomp
migrations:
  - package: example.com/migrations/m1
`,
		})
		_, stderr, err := runGenerator(dir)
		Expect(err).To(HaveOccurred())
		Expect(stderr).To(SatisfyAny(
			ContainSubstring("minVersion"),
			ContainSubstring("maxVersion"),
		))
	})
})
