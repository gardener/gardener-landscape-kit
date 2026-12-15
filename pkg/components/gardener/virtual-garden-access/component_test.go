// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package virtualgardenaccess_test

import (
	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/afero"

	"github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	"github.com/gardener/gardener-landscape-kit/pkg/cmd"
	generateoptions "github.com/gardener/gardener-landscape-kit/pkg/cmd/generate/options"
	"github.com/gardener/gardener-landscape-kit/pkg/components"
	. "github.com/gardener/gardener-landscape-kit/pkg/components/gardener/virtual-garden-access"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/test"
)

var _ = Describe("Component Generation", func() {
	var (
		fs           afero.Afero
		cmdOpts      *cmd.Options
		generateOpts *generateoptions.Options
	)

	BeforeEach(func() {
		fs = afero.Afero{Fs: afero.NewMemMapFs()}
		cmdOpts = &cmd.Options{Log: logr.Discard()}
		generateOpts = &generateoptions.Options{
			TargetDirPath: "/repo/baseDir",
			Options:       cmdOpts,
			Config:        &v1alpha1.LandscapeKitConfiguration{},
		}
		v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(generateOpts.Config)
	})

	Describe("#GenerateBase", func() {
		var opts components.RepositoryOptions

		BeforeEach(func() {
			var err error
			opts, err = components.NewRepositoryOptions(generateOpts, fs)
			Expect(err).ToNot(HaveOccurred())
		})

		It("should generate the component base", func() {
			component, err := NewComponent()
			Expect(err).NotTo(HaveOccurred())
			Expect(component.GenerateBase(components.NewContext(), test.ComponentOptions(component, opts))).To(Succeed())

			for _, file := range []string{
				"/repo/baseDir/.glk/defaults/components/gardener/virtual-garden-access/virtual-garden-access-flux.yaml",
				"/repo/baseDir/components/gardener/virtual-garden-access/virtual-garden-access-flux.yaml",
			} {
				content, err := fs.ReadFile(file)
				Expect(err).ToNot(HaveOccurred())
				Expect(string(content)).To(And(
					ContainSubstring("Secret"),
					ContainSubstring("ManagedResource"),
					ContainSubstring("resources.gardener.cloud/class: garden"),
					ContainSubstring("serviceaccount.resources.gardener.cloud/namespace: kube-system"),
				))
			}

			content, err := fs.ReadFile("/repo/baseDir/components/gardener/virtual-garden-access/kustomization.yaml")
			Expect(err).ToNot(HaveOccurred())
			Expect(string(content)).To(ContainSubstring("- virtual-garden-access-flux.yaml"))
		})
	})

	Describe("#GenerateLandscape", func() {
		BeforeEach(func() {
			generateOpts.TargetDirPath = "/repo"
			generateOpts.Config = &v1alpha1.LandscapeKitConfiguration{
				Repositories: &v1alpha1.RepositoriesConfig{
					Base: &v1alpha1.BaseRepositoryConfig{Target: "."},
					Landscape: &v1alpha1.LandscapeRepositoryConfig{
						BaseLink: "./baseDir",
						Target:   "./landscapeDir",
					},
				},
			}
			v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(generateOpts.Config)
		})

		It("generates landscape manifests without writing to the base repository", func() {
			component, err := NewComponent()
			Expect(err).NotTo(HaveOccurred())
			landscapeOpts, err := components.NewRepositoryLandscapeOptions(generateOpts, fs)
			Expect(err).ToNot(HaveOccurred())
			Expect(component.GenerateLandscape(components.NewContext(), test.ComponentLandscapeOptions(component, landscapeOpts))).To(Succeed())

			exists, err := fs.DirExists("/repo/baseDir")
			Expect(err).ToNot(HaveOccurred())
			Expect(exists).To(BeFalse())

			content, err := fs.ReadFile("/repo/landscapeDir/components/gardener/virtual-garden-access/flux-kustomization.yaml")
			Expect(err).ToNot(HaveOccurred())
			Expect(string(content)).To(ContainSubstring(`path: "landscapeDir/components/gardener/virtual-garden-access"`))

			content, err = fs.ReadFile("/repo/landscapeDir/components/gardener/virtual-garden-access/kustomization.yaml")
			Expect(err).ToNot(HaveOccurred())
			Expect(string(content)).To(ContainSubstring(`- "../../../../baseDir/components/gardener/virtual-garden-access"`))
		})
	})
})
