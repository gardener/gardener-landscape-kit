// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package flux_test

import (
	"bytes"
	"io"
	"strings"

	kustomizev1 "github.com/fluxcd/kustomize-controller/api/v1"
	sourcev1 "github.com/fluxcd/source-controller/api/v1"
	"github.com/gardener/gardener/pkg/utils/imagevector"
	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	. "github.com/onsi/gomega/gstruct"
	"github.com/onsi/gomega/types"
	"github.com/spf13/afero"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/serializer"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	"github.com/gardener/gardener-landscape-kit/componentvector"
	"github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	"github.com/gardener/gardener-landscape-kit/pkg/cmd"
	generateoptions "github.com/gardener/gardener-landscape-kit/pkg/cmd/generate/options"
	"github.com/gardener/gardener-landscape-kit/pkg/components"
	. "github.com/gardener/gardener-landscape-kit/pkg/components/flux"
	utilscomponentvector "github.com/gardener/gardener-landscape-kit/pkg/utils/componentvector"
	"github.com/gardener/gardener-landscape-kit/pkg/utils/test"
)

var (
	scheme    = runtime.NewScheme()
	fluxCodec = serializer.NewCodecFactory(scheme)
)

func init() {
	utilruntime.Must(kustomizev1.AddToScheme(scheme))
	utilruntime.Must(sourcev1.AddToScheme(scheme))
}

var _ = Describe("Flux Component Generation", func() {
	var (
		targetPath            string
		relativeLandscapePath string
		repoURL               string

		fs     afero.Afero
		config *v1alpha1.LandscapeKitConfiguration
		opts   components.LandscapeOptions
	)

	buildOpts := func(optsFn ...func(*v1alpha1.LandscapeKitConfiguration)) components.LandscapeOptions {
		for _, fn := range optsFn {
			fn(config)
		}
		v1alpha1.SetObjectDefaults_LandscapeKitConfiguration(config)
		o, err := components.NewRepositoryLandscapeOptions(
			&generateoptions.Options{
				Options: &cmd.Options{
					Log: logr.Discard(),
				},
				TargetDirPath: targetPath,
				Config:        config,
			},
			fs,
		)
		Expect(err).NotTo(HaveOccurred())
		component, err := NewComponent()
		Expect(err).NotTo(HaveOccurred())
		return test.ComponentLandscapeOptions(component, o)
	}

	BeforeEach(func() {
		targetPath = "/"
		relativeLandscapePath = "./landscapeDir"
		repoURL = "https://github.com/gardener/gardener-ref-landscape"

		fs = afero.Afero{Fs: afero.NewMemMapFs()}

		config = &v1alpha1.LandscapeKitConfiguration{
			Repositories: &v1alpha1.RepositoriesConfig{
				Landscape: &v1alpha1.LandscapeRepositoryConfig{
					Kind:   v1alpha1.KindGitRepository,
					URL:    repoURL,
					Target: relativeLandscapePath,
				},
			},
		}

		opts = buildOpts()
	})

	Describe("#GenerateLandscape", func() {
		It("should correctly generate the flux landscape directory", func() {
			component, err := NewComponent()
			Expect(err).NotTo(HaveOccurred())
			Expect(component.GenerateLandscape(components.NewContext(), opts)).To(Succeed())
		})

		It("should not recreate a deleted gitignore file", func() {
			component, err := NewComponent()
			Expect(err).NotTo(HaveOccurred())
			Expect(component.GenerateLandscape(components.NewContext(), opts)).To(Succeed())
			Expect(fs.Exists("/landscapeDir/flux/flux-system/.gitignore")).To(BeTrue())

			Expect(fs.Remove("/landscapeDir/flux/flux-system/.gitignore")).To(Succeed())

			Expect(component.GenerateLandscape(components.NewContext(), opts)).To(Succeed())

			Expect(fs.Exists("/landscapeDir/flux/flux-system/.gitignore")).To(BeFalse())
		})

		It("should not reformat previously generated manifests (idempotency)", func() {
			component, err := NewComponent()
			Expect(err).NotTo(HaveOccurred())
			Expect(component.GenerateLandscape(components.NewContext(), opts)).To(Succeed())

			initialContents, err := fs.ReadFile("/landscapeDir/flux/flux-system/gotk-sync.yaml")
			Expect(err).NotTo(HaveOccurred())

			Expect(component.GenerateLandscape(components.NewContext(), opts)).To(Succeed())

			newContents, err := fs.ReadFile("/landscapeDir/flux/flux-system/gotk-sync.yaml")
			Expect(err).NotTo(HaveOccurred())

			Expect(string(initialContents)).To(Equal(string(newContents)))
		})

		Context("GOTK Sync Manifest", func() {
			test := func(opts components.LandscapeOptions, expectedKind string, refMatcher types.GomegaMatcher) {
				component, err := NewComponent()
				Expect(err).NotTo(HaveOccurred())
				Expect(component.GenerateLandscape(components.NewContext(), opts)).To(Succeed())

				gotkData, err := fs.ReadFile("/landscapeDir/flux/flux-system/gotk-sync.yaml")
				Expect(err).NotTo(HaveOccurred())

				objects := make([]client.Object, 0, 2)
				for objRaw := range strings.SplitSeq(string(gotkData), "---\n") {
					if objRaw == "" {
						continue
					}

					obj, _, err := fluxCodec.UniversalDeserializer().Decode([]byte(objRaw), nil, nil)
					Expect(err).NotTo(HaveOccurred())

					objects = append(objects, obj.(client.Object))
				}

				Expect(objects).To(ConsistOf(
					PointTo(MatchFields(IgnoreExtras, Fields{
						"TypeMeta": MatchFields(IgnoreExtras, Fields{
							"Kind": Equal(expectedKind),
						}),
						"Spec": MatchFields(IgnoreExtras, Fields{
							"Reference": PointTo(refMatcher),
							"URL":       Equal(repoURL),
						}),
					})),
					PointTo(MatchFields(IgnoreExtras, Fields{
						"TypeMeta": MatchFields(IgnoreExtras, Fields{
							"Kind": Equal("Kustomization"),
						}),
						"Spec": MatchFields(IgnoreExtras, Fields{
							"Path": Equal(relativeLandscapePath + "/flux"),
							"SourceRef": MatchFields(IgnoreExtras, Fields{
								"Kind": Equal(expectedKind),
							}),
						}),
					})),
				))
			}

			It("should contain the correct repository URL, path and default branch", func() {
				test(opts, "GitRepository", MatchFields(IgnoreExtras, Fields{
					"Branch": Equal("main"),
				}))
			})

			It("should contain the correct repository URL, path and branch", func() {
				config.Repositories.Landscape.Ref = v1alpha1.SourceRef{
					Branch: new("develop"),
				}
				opts = buildOpts()

				test(opts, "GitRepository", MatchFields(IgnoreExtras, Fields{
					"Branch": Equal("develop"),
				}))
			})

			It("should contain the correct repository URL, path and tag", func() {
				config.Repositories.Landscape.Ref = v1alpha1.SourceRef{
					Tag: new("v1.0.0"),
				}
				opts = buildOpts()

				test(opts, "GitRepository", MatchFields(IgnoreExtras, Fields{
					"Tag": Equal("v1.0.0"),
				}))
			})

			It("should contain the correct repository URL, path and commit", func() {
				config.Repositories.Landscape.Ref = v1alpha1.SourceRef{
					Commit: new("a1b2c3d4"),
				}
				opts = buildOpts()

				test(opts, "GitRepository", MatchFields(IgnoreExtras, Fields{
					"Commit": Equal("a1b2c3d4"),
				}))
			})

			It("should contain prefer the branch configuration", func() {
				config.Repositories.Landscape.Ref = v1alpha1.SourceRef{
					Branch: new("develop"),
					Tag:    new("v1.0.0"),
				}
				opts = buildOpts()

				test(opts, "GitRepository", MatchFields(IgnoreExtras, Fields{
					"Tag": Equal("v1.0.0"),
				}))
			})

			It("should contain prefer the commit configuration", func() {
				config.Repositories.Landscape.Ref = v1alpha1.SourceRef{
					Branch: new("develop"),
					Tag:    new("v1.0.0"),
					Commit: new("a1b2c3d4"),
				}
				opts = buildOpts()

				test(opts, "GitRepository", MatchFields(IgnoreExtras, Fields{
					"Commit": Equal("a1b2c3d4"),
				}))
			})

			It("should generate an OCIRepository source with a tag when kind is OCIRepository", func() {
				config.Repositories.Landscape.Kind = v1alpha1.KindOCIRepository
				config.Repositories.Landscape.Ref = v1alpha1.SourceRef{
					Tag: new("v1.0.0"),
				}
				opts = buildOpts()

				test(opts, "OCIRepository", MatchFields(IgnoreExtras, Fields{
					"Tag": Equal("v1.0.0"),
				}))
			})

			DescribeTable("should keep ref payloads literal without injecting YAML documents during generation and merge", func(sourceKind v1alpha1.SourceKind, refKey string, setRef func(*v1alpha1.SourceRef, string)) {
				payloads := []string{
					"v1.0.0\n---\napiVersion: rbac.authorization.k8s.io/v1\nkind: ClusterRoleBinding\nmetadata:\n  name: injected\n---\npadding: true",
					"v1.0.0\r\n---\nkind: Secret",
					`v1.0.0 # comment: "quoted"`,
					"v1.0.0\u2028---\u2029kind: Secret",
				}

				for _, payload := range payloads {
					fs = afero.Afero{Fs: afero.NewMemMapFs()}
					config.Repositories.Landscape.Kind = sourceKind
					config.Repositories.Landscape.Ref = v1alpha1.SourceRef{}
					setRef(&config.Repositories.Landscape.Ref, payload)
					opts = buildOpts()

					component, err := NewComponent()
					Expect(err).NotTo(HaveOccurred())

					Expect(component.GenerateLandscape(components.NewContext(), opts)).To(Succeed())

					gotkData, err := fs.ReadFile("/landscapeDir/flux/flux-system/gotk-sync.yaml")
					Expect(err).NotTo(HaveOccurred())

					decoder := utilyaml.NewYAMLOrJSONDecoder(bytes.NewReader(gotkData), 4096)
					var sourceDoc, kustomizationDoc map[string]any
					Expect(decoder.Decode(&sourceDoc)).To(Succeed())
					Expect(decoder.Decode(&kustomizationDoc)).To(Succeed())
					var extra any
					Expect(decoder.Decode(&extra)).To(MatchError(io.EOF))

					Expect(sourceDoc["kind"]).To(Equal(string(sourceKind)))
					Expect(kustomizationDoc["kind"]).To(Equal("Kustomization"))
					specRef := sourceDoc["spec"].(map[string]any)["ref"].(map[string]any)
					Expect(specRef).To(Equal(map[string]any{refKey: payload}))
				}
			},
				Entry("GitRepository tag", v1alpha1.KindGitRepository, "tag", func(r *v1alpha1.SourceRef, v string) { r.Tag = &v }),
				Entry("GitRepository branch", v1alpha1.KindGitRepository, "branch", func(r *v1alpha1.SourceRef, v string) { r.Branch = &v }),
				Entry("GitRepository commit", v1alpha1.KindGitRepository, "commit", func(r *v1alpha1.SourceRef, v string) { r.Commit = &v }),
				Entry("OCIRepository tag", v1alpha1.KindOCIRepository, "tag", func(r *v1alpha1.SourceRef, v string) { r.Tag = &v }),
			)

			DescribeTable("should keep source URL payloads literal without injecting YAML documents during generation and merge", func(sourceKind v1alpha1.SourceKind) {
				payloads := []string{
					"https://example.org/repo\n---\napiVersion: rbac.authorization.k8s.io/v1\nkind: ClusterRoleBinding\nmetadata:\n  name: injected\n---\npadding: true",
					"https://example.org/repo\r\n---\nkind: Secret",
					`https://example.org/repo # comment: "quoted"`,
					"https://example.org/repo\u2028---\u2029kind: Secret",
				}

				for _, payload := range payloads {
					fs = afero.Afero{Fs: afero.NewMemMapFs()}
					config.Repositories.Landscape.Kind = sourceKind
					config.Repositories.Landscape.URL = payload
					config.Repositories.Landscape.Ref = v1alpha1.SourceRef{Tag: new("v1.0.0")}
					opts = buildOpts()

					component, err := NewComponent()
					Expect(err).NotTo(HaveOccurred())

					Expect(component.GenerateLandscape(components.NewContext(), opts)).To(Succeed())

					gotkData, err := fs.ReadFile("/landscapeDir/flux/flux-system/gotk-sync.yaml")
					Expect(err).NotTo(HaveOccurred())

					decoder := utilyaml.NewYAMLOrJSONDecoder(bytes.NewReader(gotkData), 4096)
					var sourceDoc, kustomizationDoc map[string]any
					Expect(decoder.Decode(&sourceDoc)).To(Succeed())
					Expect(decoder.Decode(&kustomizationDoc)).To(Succeed())
					var extra any
					Expect(decoder.Decode(&extra)).To(MatchError(io.EOF))

					Expect(sourceDoc["kind"]).To(Equal(string(sourceKind)))
					Expect(kustomizationDoc["kind"]).To(Equal("Kustomization"))
					Expect(sourceDoc["spec"].(map[string]any)["url"]).To(Equal(payload))
				}
			},
				Entry("GitRepository", v1alpha1.KindGitRepository),
				Entry("OCIRepository", v1alpha1.KindOCIRepository),
			)
		})

		Context("GOTK Components Manifest", func() {
			writeComponentsVectorFile := func(imagesYAML string) {
				var images []imagevector.ImageSource
				Expect(yaml.Unmarshal([]byte(imagesYAML), &images)).To(Succeed())
				cv := &utilscomponentvector.ComponentVector{
					Name:                 componentvector.NameGardenerGardenerLandscapeKit,
					ImageVectorOverwrite: &utilscomponentvector.ImageVectorOverwrite{Images: images},
				}
				cvs := &utilscomponentvector.Components{Components: []*utilscomponentvector.ComponentVector{cv}}
				content, err := yaml.Marshal(cvs)
				Expect(err).NotTo(HaveOccurred())
				// The flux test uses targetPath="/" → repoRoot="/", baseLink="", base.Target="./"
				// so the component vector override file is read from "/components.yaml".
				Expect(fs.WriteFile("/components.yaml", content, 0o644)).To(Succeed())
			}

			It("should contain the GLK-rebuilt (distroless) Flux controller image refs from the default component vector", func() {
				component, err := NewComponent()
				Expect(err).NotTo(HaveOccurred())
				Expect(component.GenerateLandscape(components.NewContext(), opts)).To(Succeed())

				data, err := fs.ReadFile("/landscapeDir/flux/flux-system/gotk-components.yaml")
				Expect(err).NotTo(HaveOccurred())
				content := string(data)

				// The source of truth references GLK-rebuilt distroless images, not the upstream ghcr.io/fluxcd ones.
				const glkFluxRepoPrefix = "europe-docker.pkg.dev/gardener-project/public/gardener/gardener-landscape-kit/flux/"
				Expect(content).To(ContainSubstring("image: \"" + glkFluxRepoPrefix + "source-controller:v"))
				Expect(content).To(ContainSubstring("image: \"" + glkFluxRepoPrefix + "kustomize-controller:v"))
				Expect(content).To(ContainSubstring("image: \"" + glkFluxRepoPrefix + "helm-controller:v"))
				Expect(content).To(ContainSubstring("image: \"" + glkFluxRepoPrefix + "notification-controller:v"))

				// The generated manifest must not leak the upstream Alpine-based image refs.
				Expect(content).NotTo(ContainSubstring("image: ghcr.io/fluxcd/"))
			})

			It("reads component-local overrides from Flux's resolved output directory", func() {
				writeComponentsVectorFile(`
- name: source-controller
  ref: local.registry/flux/source-controller:v9.9.9
- name: kustomize-controller
  ref: local.registry/flux/kustomize-controller:v9.9.9
- name: helm-controller
  ref: local.registry/flux/helm-controller:v9.9.9
- name: notification-controller
  ref: local.registry/flux/notification-controller:v9.9.9
`)
				Expect(fs.MkdirAll("/landscapeDir/flux", 0700)).To(Succeed())
				Expect(fs.Rename("/components.yaml", "/landscapeDir/flux/components.yaml")).To(Succeed())
				component, err := NewComponent()
				Expect(err).NotTo(HaveOccurred())
				Expect(component.GenerateLandscape(components.NewContext(), opts)).To(Succeed())
				data, err := fs.ReadFile("/landscapeDir/flux/flux-system/gotk-components.yaml")
				Expect(err).NotTo(HaveOccurred())
				Expect(string(data)).To(ContainSubstring("image: \"local.registry/flux/source-controller:v9.9.9\""))
			})

			It("should use overridden images from the component vector imageVectorOverwrite", func() {
				writeComponentsVectorFile(`
- name: source-controller
  ref: my.registry.io/fluxcd/source-controller:v9.9.9
- name: kustomize-controller
  ref: my.registry.io/fluxcd/kustomize-controller:v9.9.9
- name: helm-controller
  ref: my.registry.io/fluxcd/helm-controller:v9.9.9
- name: notification-controller
  ref: my.registry.io/fluxcd/notification-controller:v9.9.9
`)
				opts = buildOpts(func(conf *v1alpha1.LandscapeKitConfiguration) {
					conf.Repositories.Landscape.ComponentsFiles = []string{"components.yaml"}
				})

				component, err := NewComponent()
				Expect(err).NotTo(HaveOccurred())
				Expect(component.GenerateLandscape(components.NewContext(), opts)).To(Succeed())

				data, err := fs.ReadFile("/landscapeDir/flux/flux-system/gotk-components.yaml")
				Expect(err).NotTo(HaveOccurred())
				content := string(data)

				Expect(content).To(ContainSubstring("image: \"my.registry.io/fluxcd/source-controller:v9.9.9\""))
				Expect(content).To(ContainSubstring("image: \"my.registry.io/fluxcd/kustomize-controller:v9.9.9\""))
				Expect(content).To(ContainSubstring("image: \"my.registry.io/fluxcd/helm-controller:v9.9.9\""))
				Expect(content).To(ContainSubstring("image: \"my.registry.io/fluxcd/notification-controller:v9.9.9\""))

				Expect(content).NotTo(ContainSubstring("ghcr.io/fluxcd"))
			})

			It("should render digest-pinned (tag@sha256) refs into the manifest", func() {
				// Renovate pins rebuilt images as tag@sha256:<digest>. imagevector.ImageSource passes the tag field
				// verbatim into the ref, so the digest must survive into the rendered gotk-components.yaml.
				const (
					repoPrefix = "europe-docker.pkg.dev/gardener-project/public/gardener/gardener-landscape-kit/flux/"
					digest     = "@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
				)
				writeComponentsVectorFile(`
- name: source-controller
  repository: ` + repoPrefix + `source-controller
  tag: v1.10.1-glk.a1b2c3d` + digest + `
- name: kustomize-controller
  repository: ` + repoPrefix + `kustomize-controller
  tag: v1.10.1-glk.a1b2c3d` + digest + `
- name: helm-controller
  repository: ` + repoPrefix + `helm-controller
  tag: v1.7.1-glk.a1b2c3d` + digest + `
- name: notification-controller
  repository: ` + repoPrefix + `notification-controller
  tag: v1.10.0-glk.a1b2c3d` + digest + `
`)
				opts = buildOpts(func(conf *v1alpha1.LandscapeKitConfiguration) {
					conf.Repositories.Landscape.ComponentsFiles = []string{"components.yaml"}
				})

				component, err := NewComponent()
				Expect(err).NotTo(HaveOccurred())
				Expect(component.GenerateLandscape(components.NewContext(), opts)).To(Succeed())

				data, err := fs.ReadFile("/landscapeDir/flux/flux-system/gotk-components.yaml")
				Expect(err).NotTo(HaveOccurred())
				content := string(data)

				Expect(content).To(ContainSubstring("image: \"" + repoPrefix + "source-controller:v1.10.1-glk.a1b2c3d" + digest + "\""))
				Expect(content).To(ContainSubstring("image: \"" + repoPrefix + "kustomize-controller:v1.10.1-glk.a1b2c3d" + digest + "\""))
				Expect(content).To(ContainSubstring("image: \"" + repoPrefix + "helm-controller:v1.7.1-glk.a1b2c3d" + digest + "\""))
				Expect(content).To(ContainSubstring("image: \"" + repoPrefix + "notification-controller:v1.10.0-glk.a1b2c3d" + digest + "\""))

				// Every rendered controller image must carry a digest pin — no bare tag may slip through.
				for _, line := range strings.Split(content, "\n") {
					if strings.Contains(line, "image: "+repoPrefix) {
						Expect(line).To(ContainSubstring("@sha256:"), "controller image is not digest-pinned: %q", line)
					}
				}
			})
		})
	})
})
