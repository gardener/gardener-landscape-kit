// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
	"fmt"
	"strings"

	sourcev1 "github.com/fluxcd/source-controller/api/v1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	. "github.com/onsi/gomega/gstruct"
	"k8s.io/apimachinery/pkg/util/validation/field"

	"github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
	. "github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1/validation"
)

var _ = Describe("Validation", func() {
	Describe("#ValidateLandscapeKitConfiguration", func() {
		It("should pass if no OCM or Repositories config is provided", func() {
			conf := &v1alpha1.LandscapeKitConfiguration{}

			errList := ValidateLandscapeKitConfiguration(conf)
			Expect(errList).To(BeEmpty())
		})

		It("should pass with a valid configuration", func() {
			conf := &v1alpha1.LandscapeKitConfiguration{
				OCM: &v1alpha1.OCMConfig{
					Repositories: []string{"https://example.com/repo"},
					RootComponent: v1alpha1.OCMComponent{
						Name:    "example.com/org/component",
						Version: "1.0.0",
					},
				},
				Repositories: &v1alpha1.RepositoriesConfig{
					Base: &v1alpha1.BaseRepositoryConfig{
						Target: "base",
					},
					Landscape: &v1alpha1.LandscapeRepositoryConfig{
						Kind: v1alpha1.KindGitRepository,
						URL:  "https://github.com/gardener/gardener-landscape-kit",
						Ref: v1alpha1.SourceRef{
							Branch: new("main"),
						},
						BaseLink: "base",
						Target:   "landscape",
					},
				},
			}

			errList := ValidateLandscapeKitConfiguration(conf)
			Expect(errList).To(BeEmpty())
		})

		Context("Repositories Configuration", func() {
			DescribeTable("rejects unsafe repository paths", func(directory string) {
				conf := &v1alpha1.LandscapeKitConfiguration{Repositories: &v1alpha1.RepositoriesConfig{
					Base: &v1alpha1.BaseRepositoryConfig{Target: directory},
					Landscape: &v1alpha1.LandscapeRepositoryConfig{
						Kind: v1alpha1.KindGitRepository, URL: "https://example.org/repo",
						Ref: v1alpha1.SourceRef{Branch: new("main")}, Target: directory, BaseLink: directory,
					},
				}}
				errors := ValidateLandscapeKitConfiguration(conf)
				Expect(errors).To(HaveLen(3))
				for _, err := range errors {
					Expect(err.Type).To(Equal(field.ErrorTypeInvalid))
				}
			},
				Entry("absolute", "/outside"),
				Entry("parent traversal", "../outside"),
				Entry("normalized traversal", "content/../outside"),
				Entry("backslash", `content\outside`),
				Entry("control character", "content\x00outside"),
				Entry("Git metadata", "content/.git"),
				Entry("GLK metadata", ".glk/content"),
			)

			It("should pass with a valid configuration", func() {
				conf := &v1alpha1.LandscapeKitConfiguration{
					Repositories: &v1alpha1.RepositoriesConfig{
						Base: &v1alpha1.BaseRepositoryConfig{
							Target: "base",
						},
						Landscape: &v1alpha1.LandscapeRepositoryConfig{
							Kind:     v1alpha1.KindGitRepository,
							URL:      "https://github.com/gardener/gardener-landscape-kit",
							Ref:      v1alpha1.SourceRef{Branch: new("main")},
							BaseLink: "base",
							Target:   "landscape",
						},
					},
				}

				errList := ValidateLandscapeKitConfiguration(conf)
				Expect(errList).To(BeEmpty())
			})

			It("should fail if Repositories config is invalid", func() {
				conf := &v1alpha1.LandscapeKitConfiguration{
					Repositories: &v1alpha1.RepositoriesConfig{
						Base: &v1alpha1.BaseRepositoryConfig{
							Target: "",
						},
						Landscape: &v1alpha1.LandscapeRepositoryConfig{
							Kind:     v1alpha1.KindGitRepository,
							URL:      "ftp://github.com/gardener/gardener-landscape-kit",
							Ref:      v1alpha1.SourceRef{},
							BaseLink: "",
							Target:   "",
						},
					},
				}

				errList := ValidateLandscapeKitConfiguration(conf)
				Expect(errList).To(ConsistOf(
					PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":  Equal(field.ErrorTypeInvalid),
						"Field": Equal("repositories.landscape.url"),
					})),
					PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":  Equal(field.ErrorTypeRequired),
						"Field": Equal("repositories.landscape.baseLink"),
					})),
					PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":  Equal(field.ErrorTypeRequired),
						"Field": Equal("repositories.landscape.ref"),
					})),
				))
			})

			Context("Landscape URL", func() {
				test := func(url string) field.ErrorList {
					conf := &v1alpha1.LandscapeKitConfiguration{
						Repositories: &v1alpha1.RepositoriesConfig{
							Base: &v1alpha1.BaseRepositoryConfig{Target: "base"},
							Landscape: &v1alpha1.LandscapeRepositoryConfig{
								Kind:     v1alpha1.KindGitRepository,
								URL:      url,
								BaseLink: "base",
								Target:   "landscape",
								Ref:      v1alpha1.SourceRef{Tag: new("v0.0.0")},
							},
						},
					}

					return ValidateLandscapeKitConfiguration(conf)
				}

				It("should pass with valid URL", func() {
					for _, validURL := range []string{
						"http://github.com/gardener/gardener-landscape-kit",
						"https://github.com/gardener/gardener-landscape-kit.git",
						"ssh://git@github.com:22/gardener/gardener-landscape-kit.git",
						"ssh://[2001:db8::1]:22/gardener/gardener-landscape-kit.git",
					} {
						Expect(test(validURL)).To(BeEmpty(), fmt.Sprintf("URL %s should be valid", validURL))
					}
				})

				It("should fail with invalid URL scheme", func() {
					Expect(test("ftp://github.com/gardener/gardener-landscape-kit")).To(ConsistOf(
						PointTo(MatchFields(IgnoreExtras, Fields{
							"Type":  Equal(field.ErrorTypeInvalid),
							"Field": Equal("repositories.landscape.url"),
						}))))
				})

				It("should fail with empty URL", func() {
					Expect(test("")).To(ConsistOf(
						PointTo(MatchFields(IgnoreExtras, Fields{
							"Type":  Equal(field.ErrorTypeRequired),
							"Field": Equal("repositories.landscape.url"),
						}))))
				})

				DescribeTable("should reject unsafe or malformed URLs", func(invalidURL string) {
					Expect(test(invalidURL)).To(ConsistOf(
						PointTo(MatchFields(IgnoreExtras, Fields{
							"Type":  Equal(field.ErrorTypeInvalid),
							"Field": Equal("repositories.landscape.url"),
						}))))
				},
					Entry("missing host", "https://"),
					Entry("missing host with path", "https:///org/repo"),
					Entry("LF document injection", "https://example.org/repo\n---\nkind: Secret"),
					Entry("CRLF document injection", "https://example.org/repo\r\n---\nkind: Secret"),
					Entry("Unicode NEL", "https://example.org/repo\u0085injected"),
					Entry("Unicode line separator", "https://example.org/repo\u2028---\u2028kind: Secret"),
					Entry("Unicode paragraph separator", "https://example.org/repo\u2029injected"),
					Entry("YAML comment with space", "https://example.org/repo #comment"),
					Entry("trailing space", "https://example.org/repo "),
					Entry("fragment", "https://example.org/repo#fragment"),
					Entry("double quotes", `https://example.org/repo"injected"`),
					Entry("single quotes", "https://example.org/repo'injected'"),
					Entry("backslash", `https://example.org/repo\injected`),
					Entry("backtick", "https://example.org/repo`injected`"),
				)
			})

			Context("Landscape Kind", func() {
				test := func(kind v1alpha1.SourceKind, url string, ref v1alpha1.SourceRef) field.ErrorList {
					conf := &v1alpha1.LandscapeKitConfiguration{
						Repositories: &v1alpha1.RepositoriesConfig{
							Base: &v1alpha1.BaseRepositoryConfig{Target: "base"},
							Landscape: &v1alpha1.LandscapeRepositoryConfig{
								Kind:     kind,
								URL:      url,
								Ref:      ref,
								BaseLink: "base",
								Target:   "landscape",
							},
						},
					}

					return ValidateLandscapeKitConfiguration(conf)
				}

				It("should pass with GitRepository and an http(s)/ssh URL", func() {
					Expect(test(v1alpha1.KindGitRepository, "https://github.com/gardener/gardener-landscape-kit", v1alpha1.SourceRef{Branch: new("main")})).To(BeEmpty())
				})

				It("should pass with OCIRepository and an oci URL", func() {
					Expect(test(v1alpha1.KindOCIRepository, "oci://registry.example.com/landscape", v1alpha1.SourceRef{Tag: new("v1.0.0")})).To(BeEmpty())
				})

				It("should succeed when kind is not specified (default GitRepository)", func() {
					Expect(test("", "https://github.com/gardener/gardener-landscape-kit", v1alpha1.SourceRef{Branch: new("main")})).To(BeEmpty())
				})

				It("should fail when kind is not specified and URL uses a non-Git scheme", func() {
					for _, badURL := range []string{
						"ftp://github.com/gardener/gardener-landscape-kit",
						"oci://registry.example.com/landscape",
					} {
						Expect(test("", badURL, v1alpha1.SourceRef{Branch: new("main")})).To(ConsistOf(
							PointTo(MatchFields(IgnoreExtras, Fields{
								"Type":  Equal(field.ErrorTypeInvalid),
								"Field": Equal("repositories.landscape.url"),
							})),
						))
					}
				})

				It("should fail with an unsupported kind", func() {
					Expect(test("HelmRepository", "https://github.com/gardener/gardener-landscape-kit", v1alpha1.SourceRef{Branch: new("main")})).To(ConsistOf(
						PointTo(MatchFields(IgnoreExtras, Fields{
							"Type":     Equal(field.ErrorTypeNotSupported),
							"Field":    Equal("repositories.landscape.kind"),
							"BadValue": Equal(v1alpha1.SourceKind("HelmRepository")),
						})),
					))
				})

				It("should fail with GitRepository and an oci URL", func() {
					Expect(test(v1alpha1.KindGitRepository, "oci://registry.example.com/landscape", v1alpha1.SourceRef{Branch: new("main")})).To(ConsistOf(
						PointTo(MatchFields(IgnoreExtras, Fields{
							"Type":  Equal(field.ErrorTypeInvalid),
							"Field": Equal("repositories.landscape.url"),
						})),
					))
				})

				It("should fail with OCIRepository and an http URL", func() {
					Expect(test(v1alpha1.KindOCIRepository, "https://registry.example.com/landscape", v1alpha1.SourceRef{Tag: new("v1.0.0")})).To(ConsistOf(
						PointTo(MatchFields(IgnoreExtras, Fields{
							"Type":  Equal(field.ErrorTypeInvalid),
							"Field": Equal("repositories.landscape.url"),
						})),
					))
				})

				It("should fail with OCIRepository and a branch ref", func() {
					Expect(test(v1alpha1.KindOCIRepository, "oci://registry.example.com/landscape", v1alpha1.SourceRef{Branch: new("main")})).To(ConsistOf(
						PointTo(MatchFields(IgnoreExtras, Fields{
							"Type":  Equal(field.ErrorTypeForbidden),
							"Field": Equal("repositories.landscape.ref.branch"),
						})),
					))
				})
			})

			Context("Landscape Reference", func() {
				test := func(ref v1alpha1.SourceRef) field.ErrorList {
					conf := &v1alpha1.LandscapeKitConfiguration{
						Repositories: &v1alpha1.RepositoriesConfig{
							Base: &v1alpha1.BaseRepositoryConfig{Target: "base"},
							Landscape: &v1alpha1.LandscapeRepositoryConfig{
								Kind:     v1alpha1.KindGitRepository,
								URL:      "https://github.com/gardener/gardener-landscape-kit",
								Ref:      ref,
								BaseLink: "base",
								Target:   "landscape",
							},
						},
					}

					return ValidateLandscapeKitConfiguration(conf)
				}

				It("should pass with valid refs", func() {
					for _, ref := range []v1alpha1.SourceRef{
						{Branch: new("main")},
						{Branch: new("release/v1.10")},
						{Branch: new("feat/my_branch-1.0")},
						{Tag: new("v1.0.0")},
						{Tag: new("v1.0.0-rc.1+build.123")},
						{Commit: new("abc123def456")},
						{Commit: new("0123456789ABCDEF")},
					} {
						Expect(test(ref)).To(BeEmpty(), fmt.Sprintf("Git ref %+v should be valid", ref))
					}
				})

				It("should fail with empty refs", func() {
					for _, refAndField := range []struct {
						ref   v1alpha1.SourceRef
						field string
					}{
						{v1alpha1.SourceRef{Branch: new("")}, "repositories.landscape.ref.branch"},
						{v1alpha1.SourceRef{Tag: new("")}, "repositories.landscape.ref.tag"},
						{v1alpha1.SourceRef{Commit: new("")}, "repositories.landscape.ref.commit"},
					} {
						Expect(test(refAndField.ref)).To(ConsistOf(
							PointTo(MatchFields(IgnoreExtras, Fields{
								"Type":  Equal(field.ErrorTypeInvalid),
								"Field": Equal(refAndField.field),
							}))))
					}
				})

				DescribeTable("should reject unsafe or malformed ref values", func(payload string) {
					for _, refAndField := range []struct {
						ref   v1alpha1.SourceRef
						field string
					}{
						{v1alpha1.SourceRef{Branch: new(payload)}, "repositories.landscape.ref.branch"},
						{v1alpha1.SourceRef{Tag: new(payload)}, "repositories.landscape.ref.tag"},
						{v1alpha1.SourceRef{Commit: new(payload)}, "repositories.landscape.ref.commit"},
					} {
						Expect(test(refAndField.ref)).To(ConsistOf(
							PointTo(MatchFields(IgnoreExtras, Fields{
								"Type":  Equal(field.ErrorTypeInvalid),
								"Field": Equal(refAndField.field),
							}))))
					}
				},
					Entry("YAML document injection via LF", "v1.0.0\n---\nkind: ClusterRoleBinding"),
					Entry("YAML document injection via CRLF", "v1.0.0\r\n---\nkind: Secret"),
					Entry("Unicode NEL", "v1.0.0\u0085injected"),
					Entry("Unicode line separator", "v1.0.0\u2028---\u2028kind: Secret"),
					Entry("Unicode paragraph separator", "v1.0.0\u2029injected"),
					Entry("NUL byte", "v1.0.0\x00"),
					Entry("tab character", "v1.0.0\tbad"),
					Entry("YAML comment", "v1.0.0 #comment"),
					Entry("YAML mapping colon", "v1.0.0: injected"),
					Entry("double quotes", `v1.0.0"injected"`),
					Entry("single quotes", "v1.0.0'injected'"),
					Entry("backslash", `v1.0.0\injected`),
					Entry("YAML flow mapping", "{v1.0.0}"),
					Entry("YAML flow sequence", "[v1.0.0]"),
					Entry("leading dash / document separator", "---"),
					Entry("parent traversal", "release/.."),
					Entry("double slash", "release//v1"),
					Entry("leading slash", "/main"),
					Entry("trailing slash", "main/"),
					Entry("leading dot", ".hidden"),
					Entry("trailing dot", "v1.0.0."),
				)

				It("should reject non-hexadecimal commit SHAs", func() {
					Expect(test(v1alpha1.SourceRef{Commit: new("v1.0.0")})).To(ConsistOf(
						PointTo(MatchFields(IgnoreExtras, Fields{
							"Type":  Equal(field.ErrorTypeInvalid),
							"Field": Equal("repositories.landscape.ref.commit"),
						}))))
				})
			})

			Context("Landscape Repository Refs", func() {
				const (
					validGitURL = "https://github.com/gardener/gardener-landscape-kit"
					validOCIURL = "oci://registry.example.com/landscape"
					validSHA256 = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
					validSHA384 = "sha384:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
					validSHA512 = "sha512:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
				)

				validateLandscape := func(landscape *v1alpha1.LandscapeRepositoryConfig) field.ErrorList {
					conf := &v1alpha1.LandscapeKitConfiguration{
						Repositories: &v1alpha1.RepositoriesConfig{
							Base:      &v1alpha1.BaseRepositoryConfig{Target: "base"},
							Landscape: landscape,
						},
					}
					return ValidateLandscapeKitConfiguration(conf)
				}

				It("should reject setting both gitRepositoryRef and ociRepositoryRef", func() {
					errList := validateLandscape(&v1alpha1.LandscapeRepositoryConfig{
						URL:              validGitURL,
						GitRepositoryRef: &sourcev1.GitRepositoryRef{Branch: "main"},
						OCIRepositoryRef: &sourcev1.OCIRepositoryRef{Tag: "v1.0.0"},
						BaseLink:         "base",
						Target:           "landscape",
					})
					Expect(errList).To(ConsistOf(
						PointTo(MatchFields(IgnoreExtras, Fields{
							"Type":  Equal(field.ErrorTypeForbidden),
							"Field": Equal("repositories.landscape"),
						})),
					))
				})

				It("should reject gitRepositoryRef with an oci URL", func() {
					errList := validateLandscape(&v1alpha1.LandscapeRepositoryConfig{
						URL:              validOCIURL,
						GitRepositoryRef: &sourcev1.GitRepositoryRef{Branch: "main"},
						BaseLink:         "base",
						Target:           "landscape",
					})
					Expect(errList).To(ConsistOf(
						PointTo(MatchFields(IgnoreExtras, Fields{
							"Type":  Equal(field.ErrorTypeInvalid),
							"Field": Equal("repositories.landscape.url"),
						})),
					))
				})

				It("should reject ociRepositoryRef with an https URL", func() {
					errList := validateLandscape(&v1alpha1.LandscapeRepositoryConfig{
						URL:              validGitURL,
						OCIRepositoryRef: &sourcev1.OCIRepositoryRef{Tag: "v1.0.0"},
						BaseLink:         "base",
						Target:           "landscape",
					})
					Expect(errList).To(ConsistOf(
						PointTo(MatchFields(IgnoreExtras, Fields{
							"Type":  Equal(field.ErrorTypeInvalid),
							"Field": Equal("repositories.landscape.url"),
						})),
					))
				})

				Context("GitRepositoryRef", func() {
					testGitRef := func(ref *sourcev1.GitRepositoryRef) field.ErrorList {
						return validateLandscape(&v1alpha1.LandscapeRepositoryConfig{
							URL:              validGitURL,
							GitRepositoryRef: ref,
							BaseLink:         "base",
							Target:           "landscape",
						})
					}

					It("should pass with valid git refs", func() {
						for _, ref := range []*sourcev1.GitRepositoryRef{
							{Branch: "main"},
							{Branch: "release/v1.10"},
							{Branch: "feat/my_branch-1.0"},
							{Tag: "v1.0.0"},
							{Tag: "v1.0.0-rc.1+build.123"},
							{SemVer: ">=1.0.0 <2.0.0"},
							{SemVer: "^1.2.3"},
							{SemVer: "~1.2.3"},
							{SemVer: "1.x"},
							{SemVer: "*"},
							{SemVer: ">=1.0.0, <2.0.0"},
							{SemVer: "1.0.0 - 2.0.0"},
							{SemVer: ">=1.0.0 || <0.5.0"},
							{Name: "refs/heads/main"},
							{Name: "refs/tags/v0.1.0"},
							{Name: "refs/pull/420/head"},
							{Name: "refs/merge-requests/1/head"},
							{Commit: "abc123def456"},
							{Commit: "0123456789ABCDEF"},
							{Branch: "main", Commit: "abc123def456"},
						} {
							Expect(testGitRef(ref)).To(BeEmpty(), fmt.Sprintf("Git ref %+v should be valid", ref))
						}
					})

					It("should fail with an empty gitRepositoryRef", func() {
						Expect(testGitRef(&sourcev1.GitRepositoryRef{})).To(ConsistOf(
							PointTo(MatchFields(IgnoreExtras, Fields{
								"Type":  Equal(field.ErrorTypeRequired),
								"Field": Equal("repositories.landscape.gitRepositoryRef"),
							})),
						))
					})

					It("should fail with whitespace-only fields", func() {
						for _, tc := range []struct {
							ref   *sourcev1.GitRepositoryRef
							field string
						}{
							{&sourcev1.GitRepositoryRef{Branch: "   "}, "repositories.landscape.gitRepositoryRef.branch"},
							{&sourcev1.GitRepositoryRef{Tag: "   "}, "repositories.landscape.gitRepositoryRef.tag"},
							{&sourcev1.GitRepositoryRef{SemVer: "   "}, "repositories.landscape.gitRepositoryRef.semver"},
							{&sourcev1.GitRepositoryRef{Name: "   "}, "repositories.landscape.gitRepositoryRef.name"},
							{&sourcev1.GitRepositoryRef{Commit: "   "}, "repositories.landscape.gitRepositoryRef.commit"},
						} {
							Expect(testGitRef(tc.ref)).To(ConsistOf(
								PointTo(MatchFields(IgnoreExtras, Fields{
									"Type":  Equal(field.ErrorTypeInvalid),
									"Field": Equal(tc.field),
								})),
							))
						}
					})

					DescribeTable("should reject unsafe or malformed git ref values", func(payload string) {
						for _, tc := range []struct {
							ref   *sourcev1.GitRepositoryRef
							field string
						}{
							{&sourcev1.GitRepositoryRef{Branch: payload}, "repositories.landscape.gitRepositoryRef.branch"},
							{&sourcev1.GitRepositoryRef{Tag: payload}, "repositories.landscape.gitRepositoryRef.tag"},
							{&sourcev1.GitRepositoryRef{SemVer: payload}, "repositories.landscape.gitRepositoryRef.semver"},
							{&sourcev1.GitRepositoryRef{Name: payload}, "repositories.landscape.gitRepositoryRef.name"},
							{&sourcev1.GitRepositoryRef{Commit: payload}, "repositories.landscape.gitRepositoryRef.commit"},
						} {
							Expect(testGitRef(tc.ref)).To(ConsistOf(
								PointTo(MatchFields(IgnoreExtras, Fields{
									"Type":  Equal(field.ErrorTypeInvalid),
									"Field": Equal(tc.field),
								})),
							))
						}
					},
						Entry("YAML document injection via LF", "v1.0.0\n---\nkind: ClusterRoleBinding"),
						Entry("YAML document injection via CRLF", "v1.0.0\r\n---\nkind: Secret"),
						Entry("Unicode NEL", "v1.0.0\u0085injected"),
						Entry("Unicode line separator", "v1.0.0\u2028---\u2028kind: Secret"),
						Entry("Unicode paragraph separator", "v1.0.0\u2029injected"),
						Entry("NUL byte", "v1.0.0\x00"),
						Entry("tab character", "v1.0.0\tbad"),
						Entry("YAML comment", "v1.0.0 #comment"),
						Entry("YAML mapping colon", "v1.0.0: injected"),
						Entry("double quotes", `v1.0.0"injected"`),
						Entry("single quotes", "v1.0.0'injected'"),
						Entry("backslash", `v1.0.0\injected`),
						Entry("YAML flow mapping", "{v1.0.0}"),
						Entry("YAML flow sequence", "[v1.0.0]"),
						Entry("leading dash / document separator", "---"),
						Entry("parent traversal", "release/.."),
						Entry("double slash", "release//v1"),
						Entry("leading slash", "/main"),
						Entry("trailing slash", "main/"),
						Entry("leading dot", ".hidden"),
						Entry("trailing dot", "v1.0.0."),
					)

					It("should reject non-hexadecimal commit SHAs", func() {
						Expect(testGitRef(&sourcev1.GitRepositoryRef{Commit: "v1.0.0"})).To(ConsistOf(
							PointTo(MatchFields(IgnoreExtras, Fields{
								"Type":  Equal(field.ErrorTypeInvalid),
								"Field": Equal("repositories.landscape.gitRepositoryRef.commit"),
							})),
						))
					})

					It("should reject invalid semver expressions", func() {
						Expect(testGitRef(&sourcev1.GitRepositoryRef{SemVer: "not-a-semver"})).To(ConsistOf(
							PointTo(MatchFields(IgnoreExtras, Fields{
								"Type":  Equal(field.ErrorTypeInvalid),
								"Field": Equal("repositories.landscape.gitRepositoryRef.semver"),
							})),
						))
					})
				})

				Context("OCIRepositoryRef", func() {
					testOCIRef := func(ref *sourcev1.OCIRepositoryRef) field.ErrorList {
						return validateLandscape(&v1alpha1.LandscapeRepositoryConfig{
							URL:              validOCIURL,
							OCIRepositoryRef: ref,
							BaseLink:         "base",
							Target:           "landscape",
						})
					}

					It("should pass with valid OCI refs", func() {
						for _, ref := range []*sourcev1.OCIRepositoryRef{
							{Tag: "v1.0.0"},
							{Tag: "latest"},
							{Tag: "v1.0.0-rc.1"},
							{Tag: "_dev_build.1"},
							{Tag: strings.Repeat("a", 128)},
							{Digest: validSHA256},
							{Digest: validSHA384},
							{Digest: validSHA512},
							{SemVer: ">=1.0.0 <2.0.0"},
							{SemVer: "^1.2.3"},
							{SemVer: "1.x", SemverFilter: `^v[0-9]+\.[0-9]+\.[0-9]+$`},
							{SemVer: ">=1.0.0", SemverFilter: `.*-alpine$`},
						} {
							Expect(testOCIRef(ref)).To(BeEmpty(), fmt.Sprintf("OCI ref %+v should be valid", ref))
						}
					})

					It("should fail with an empty ociRepositoryRef", func() {
						Expect(testOCIRef(&sourcev1.OCIRepositoryRef{})).To(ConsistOf(
							PointTo(MatchFields(IgnoreExtras, Fields{
								"Type":  Equal(field.ErrorTypeRequired),
								"Field": Equal("repositories.landscape.ociRepositoryRef"),
							})),
						))
					})

					It("should reject '+' in OCI tags", func() {
						Expect(testOCIRef(&sourcev1.OCIRepositoryRef{Tag: "v1.0.0-rc.1+build.123"})).To(ConsistOf(
							PointTo(MatchFields(IgnoreExtras, Fields{
								"Type":  Equal(field.ErrorTypeInvalid),
								"Field": Equal("repositories.landscape.ociRepositoryRef.tag"),
							})),
						))
					})

					It("should reject OCI tags exceeding 128 characters", func() {
						Expect(testOCIRef(&sourcev1.OCIRepositoryRef{Tag: strings.Repeat("a", 129)})).To(ConsistOf(
							PointTo(MatchFields(IgnoreExtras, Fields{
								"Type":  Equal(field.ErrorTypeInvalid),
								"Field": Equal("repositories.landscape.ociRepositoryRef.tag"),
							})),
						))
					})

					It("should reject invalid OCI digests", func() {
						for _, badDigest := range []string{
							"   ",
							"sha256:short",
							"sha256:" + strings.Repeat("A", 64),
							"md5:0123456789abcdef0123456789abcdef",
							"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
							validSHA256 + "\n---\nkind: Secret",
						} {
							Expect(testOCIRef(&sourcev1.OCIRepositoryRef{Digest: badDigest})).To(ConsistOf(
								PointTo(MatchFields(IgnoreExtras, Fields{
									"Type":  Equal(field.ErrorTypeInvalid),
									"Field": Equal("repositories.landscape.ociRepositoryRef.digest"),
								})),
							), fmt.Sprintf("OCI digest %q should be invalid", badDigest))
						}
					})

					It("should reject semverFilter without semver", func() {
						Expect(testOCIRef(&sourcev1.OCIRepositoryRef{Tag: "v1.0.0", SemverFilter: "^v.*$"})).To(ConsistOf(
							PointTo(MatchFields(IgnoreExtras, Fields{
								"Type":  Equal(field.ErrorTypeForbidden),
								"Field": Equal("repositories.landscape.ociRepositoryRef.semverFilter"),
							})),
						))
					})

					It("should reject invalid semverFilter regex or control characters", func() {
						for _, badFilter := range []string{
							"   ",
							"[unclosed",
							"^v.*\n---\nkind: Secret",
							"^v.*\r\n---\nkind: Secret",
							"^v.*\u0085injected",
							"^v.*\u2028kind: Secret",
							"^v.*\u2029kind: Secret",
							"^v.*\x00",
						} {
							Expect(testOCIRef(&sourcev1.OCIRepositoryRef{SemVer: ">=1.0.0", SemverFilter: badFilter})).To(ConsistOf(
								PointTo(MatchFields(IgnoreExtras, Fields{
									"Type":  Equal(field.ErrorTypeInvalid),
									"Field": Equal("repositories.landscape.ociRepositoryRef.semverFilter"),
								})),
							), fmt.Sprintf("semverFilter %q should be invalid", badFilter))
						}
					})

					DescribeTable("should reject unsafe or malformed OCI tag and semver values", func(payload string) {
						for _, tc := range []struct {
							ref   *sourcev1.OCIRepositoryRef
							field string
						}{
							{&sourcev1.OCIRepositoryRef{Tag: payload}, "repositories.landscape.ociRepositoryRef.tag"},
							{&sourcev1.OCIRepositoryRef{SemVer: payload}, "repositories.landscape.ociRepositoryRef.semver"},
						} {
							Expect(testOCIRef(tc.ref)).To(ConsistOf(
								PointTo(MatchFields(IgnoreExtras, Fields{
									"Type":  Equal(field.ErrorTypeInvalid),
									"Field": Equal(tc.field),
								})),
							))
						}
					},
						Entry("whitespace", "   "),
						Entry("YAML document injection via LF", "v1.0.0\n---\nkind: ClusterRoleBinding"),
						Entry("YAML document injection via CRLF", "v1.0.0\r\n---\nkind: Secret"),
						Entry("Unicode NEL", "v1.0.0\u0085injected"),
						Entry("Unicode line separator", "v1.0.0\u2028---\u2028kind: Secret"),
						Entry("Unicode paragraph separator", "v1.0.0\u2029injected"),
						Entry("NUL byte", "v1.0.0\x00"),
						Entry("tab character", "v1.0.0\tbad"),
						Entry("YAML comment", "v1.0.0 #comment"),
						Entry("YAML mapping colon", "v1.0.0: injected"),
						Entry("double quotes", `v1.0.0"injected"`),
						Entry("single quotes", "v1.0.0'injected'"),
						Entry("backslash", `v1.0.0\injected`),
						Entry("YAML flow mapping", "{v1.0.0}"),
						Entry("YAML flow sequence", "[v1.0.0]"),
						Entry("leading dash / document separator", "---"),
						Entry("slash", "release/v1.0.0"),
						Entry("leading dot", ".hidden"),
					)
				})
			})

			Context("Paths", func() {
				test := func(baseTarget, baseLink, landscapeTarget string) field.ErrorList {
					conf := &v1alpha1.LandscapeKitConfiguration{
						Repositories: &v1alpha1.RepositoriesConfig{
							Base: &v1alpha1.BaseRepositoryConfig{Target: baseTarget},
							Landscape: &v1alpha1.LandscapeRepositoryConfig{
								Kind:     v1alpha1.KindGitRepository,
								URL:      "https://github.com/gardener/gardener-landscape-kit",
								Ref:      v1alpha1.SourceRef{Tag: new("v1.0.0")},
								BaseLink: baseLink,
								Target:   landscapeTarget,
							},
						},
					}

					return ValidateLandscapeKitConfiguration(conf)
				}

				It("should pass with valid relative paths", func() {
					Expect(test("base", "base", "landscape")).To(BeEmpty())
					Expect(test("base/path", "base/path", "landscape/path")).To(BeEmpty())
					Expect(test("./base", "./base", "./landscape")).To(BeEmpty())
					Expect(test("./", "./", "./")).To(BeEmpty())
					Expect(test(".", ".", ".")).To(BeEmpty())
				})

				It("should fail with empty baseLink while target paths are optional", func() {
					Expect(test("", "", "")).To(ConsistOf(
						PointTo(MatchFields(IgnoreExtras, Fields{
							"Type":  Equal(field.ErrorTypeRequired),
							"Field": Equal("repositories.landscape.baseLink"),
						})),
					))
				})

				It("should fail with absolute paths", func() {
					Expect(test("/base", "/base", "/landscape")).To(ConsistOf(
						PointTo(MatchFields(IgnoreExtras, Fields{
							"Type":  Equal(field.ErrorTypeInvalid),
							"Field": Equal("repositories.base.target"),
						})),
						PointTo(MatchFields(IgnoreExtras, Fields{
							"Type":  Equal(field.ErrorTypeInvalid),
							"Field": Equal("repositories.landscape.baseLink"),
						})),
						PointTo(MatchFields(IgnoreExtras, Fields{
							"Type":  Equal(field.ErrorTypeInvalid),
							"Field": Equal("repositories.landscape.target"),
						})),
					))
				})
			})
		})

		Context("Components Configuration", func() {
			DescribeTable("target directories", func(directory string, valid bool) {
				conf := &v1alpha1.LandscapeKitConfiguration{Components: []v1alpha1.ComponentConfiguration{{Name: "garden", TargetDirectory: directory}}}
				errs := ValidateLandscapeKitConfiguration(conf)
				if valid {
					Expect(errs).To(BeEmpty())
				} else {
					Expect(errs).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
						"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("components[0].targetDirectory"),
					}))))
				}
			},
				Entry("omitted", "", true),
				Entry("nested", "gardener/garden-local", true),
				Entry("reserved Kustomize manifest", "kustomization.yaml", false),
				Entry("nested reserved Kustomize manifest", "custom/kustomization.yaml/garden", false),
				Entry("mixed-case reserved Kustomize manifest", "custom/Kustomization.YAML", false),
				Entry("reserved Flux manifest", "flux-kustomization.yaml", false),
				Entry("nested reserved Flux manifest", "custom/flux-kustomization.yaml/garden", false),
				Entry("mixed-case reserved Flux manifest", "custom/Flux-Kustomization.YAML", false),
				Entry("relative to components", "custom/garden", true),
				Entry("normalized", "./custom//garden/", false),
				Entry("components root", ".", false),
				Entry("normalized components root", "./", false),
				Entry("multiple current-directory segments", ".//./", false),
				Entry("embedded current directory", "custom/./garden", false),
				Entry("dots within directory name", "custom/garden.local", true),
				Entry("YAML comment marker", "custom/garden #blue", false),
				Entry("YAML punctuation and quotes", `custom/operator: "blue"`, false),
				Entry("absolute", "/garden", false),
				Entry("escaping parent", "../garden", false),
				Entry("embedded parent", "custom/../garden", false),
				Entry("whitespace", "   ", false),
				Entry("backslash", `custom\garden`, false),
				Entry("NUL", "garden\x00", false),
				Entry("newline", "custom/garden\nblue", false),
				Entry("tab", "custom/garden\tblue", false),
				Entry("DEL", "custom/garden\x7f", false),
				Entry("Unicode control character", "custom/garden\u0085", false),
				Entry("reserved directory", "./.glk/defaults", false),
				Entry("Git directory", ".git", false),
				Entry("Git hooks", ".git/hooks", false),
				Entry("hidden directory", ".hidden/garden", false),
				Entry("nested hidden directory", "custom/.hidden/garden", false),
				Entry("nested reserved directory", "custom/.glk/defaults", false),
				Entry("normalized hidden directory", "./custom//.hidden/./garden/", false),
				Entry("multiple leading dots", "custom/.../garden", false),
			)

			DescribeTable("fixed component target directories", func(name, directory string, valid bool) {
				errs := ValidateLandscapeKitConfiguration(&v1alpha1.LandscapeKitConfiguration{Components: []v1alpha1.ComponentConfiguration{{Name: name, TargetDirectory: directory}}})
				if valid {
					Expect(errs).To(BeEmpty())
				} else {
					Expect(errs).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
						"Type": Equal(field.ErrorTypeForbidden), "Field": Equal("components[0].targetDirectory"),
						"Detail": Equal("target directory overrides are not supported for component " + name),
					}))))
				}
			},
				Entry("default GitHub location", "github", "", true),
				Entry("explicit GitHub default", "github", ".github", false),
				Entry("relocated GitHub", "github", "custom/github", false),
				Entry("GitHub at target root", "github", ".", false),
				Entry("whitespace GitHub override", "github", "   ", false),
				Entry("default Flux location", "flux", "", true),
				Entry("explicit Flux default", "flux", "flux", false),
				Entry("relocated Flux", "flux", "gitops/flux", false),
				Entry("Flux at target root", "flux", ".", false),
				Entry("whitespace Flux override", "flux", "   ", false),
			)

			It("should pass with no components configuration", func() {
				conf := &v1alpha1.LandscapeKitConfiguration{}

				errList := ValidateLandscapeKitConfiguration(conf)
				Expect(errList).To(BeEmpty())
			})

			It("should pass with a valid list of components", func() {
				conf := &v1alpha1.LandscapeKitConfiguration{
					Components: []v1alpha1.ComponentConfiguration{
						{Name: "component-1"},
						{Name: "component-2"},
					},
				}

				errList := ValidateLandscapeKitConfiguration(conf)
				Expect(errList).To(BeEmpty())
			})

			It("should fail with duplicate component names", func() {
				conf := &v1alpha1.LandscapeKitConfiguration{
					Components: []v1alpha1.ComponentConfiguration{
						{Name: "component-1"},
						{Name: "component-2"},
						{Name: "component-1"},
					},
				}

				errList := ValidateLandscapeKitConfiguration(conf)
				Expect(errList).To(ConsistOf(
					PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":  Equal(field.ErrorTypeDuplicate),
						"Field": Equal("components[2].name"),
					})),
				))
			})

			It("should fail with an empty component name", func() {
				conf := &v1alpha1.LandscapeKitConfiguration{
					Components: []v1alpha1.ComponentConfiguration{
						{Name: "component-1"},
						{Name: ""},
					},
				}

				errList := ValidateLandscapeKitConfiguration(conf)
				Expect(errList).To(ConsistOf(
					PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":  Equal(field.ErrorTypeRequired),
						"Field": Equal("components[1].name"),
					})),
				))
			})

			It("should fail with a whitespace-only component name", func() {
				conf := &v1alpha1.LandscapeKitConfiguration{
					Components: []v1alpha1.ComponentConfiguration{
						{Name: "   "},
					},
				}

				errList := ValidateLandscapeKitConfiguration(conf)
				Expect(errList).To(ConsistOf(
					PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":  Equal(field.ErrorTypeRequired),
						"Field": Equal("components[0].name"),
					})),
				))
			})
		})

		Context("OCM Configuration", func() {
			setupOCMConfigTests(func(ocmConf *v1alpha1.OCMConfig) field.ErrorList {
				conf := &v1alpha1.LandscapeKitConfiguration{
					OCM: ocmConf,
				}
				return ValidateLandscapeKitConfiguration(conf)
			}, field.NewPath("ocm"))
		})

		Context("VersionConfig Configuration", func() {
			It("should pass with a valid DefaultVersionsUpdateStrategy", func() {
				conf := &v1alpha1.LandscapeKitConfiguration{
					VersionConfig: &v1alpha1.VersionConfiguration{
						DefaultVersionsUpdateStrategy: new(v1alpha1.DefaultVersionsUpdateStrategyReleaseBranch),
					},
				}

				errList := ValidateLandscapeKitConfiguration(conf)
				Expect(errList).To(BeEmpty())
			})
		})

		Context("MergeMode Configuration", func() {
			It("should pass with valid MergeMode values", func() {
				for _, mode := range []v1alpha1.MergeMode{
					v1alpha1.MergeModeHint,
					v1alpha1.MergeModeSilent,
				} {
					conf := &v1alpha1.LandscapeKitConfiguration{
						MergeMode: &mode,
					}
					errList := ValidateLandscapeKitConfiguration(conf)
					Expect(errList).To(BeEmpty(), fmt.Sprintf("MergeMode %q should be valid", mode))
				}
			})

			It("should pass when MergeMode is not set", func() {
				conf := &v1alpha1.LandscapeKitConfiguration{}
				errList := ValidateLandscapeKitConfiguration(conf)
				Expect(errList).To(BeEmpty())
			})

			It("should fail with an invalid MergeMode value", func() {
				invalid := v1alpha1.MergeMode("Invalid")
				conf := &v1alpha1.LandscapeKitConfiguration{
					MergeMode: &invalid,
				}

				errList := ValidateLandscapeKitConfiguration(conf)
				Expect(errList).To(ConsistOf(
					PointTo(MatchFields(IgnoreExtras, Fields{
						"Type":     Equal(field.ErrorTypeNotSupported),
						"Field":    Equal("mergeMode"),
						"BadValue": Equal(invalid),
					})),
				))
			})
		})
	})
})

func setupOCMConfigTests(test func(conf *v1alpha1.OCMConfig) field.ErrorList, baseFldPath *field.Path) {
	It("should fail if OCM config is invalid", func() {
		conf := &v1alpha1.OCMConfig{
			Repositories: []string{}, // empty repositories
			RootComponent: v1alpha1.OCMComponent{
				Name:    "", // missing name
				Version: "", // missing version
			},
		}

		errList := test(conf)
		Expect(errList).To(HaveLen(3))
	})

	It("should pass with a valid configuration", func() {
		conf := &v1alpha1.OCMConfig{
			Repositories: []string{"https://example.com/repo"},
			RootComponent: v1alpha1.OCMComponent{
				Name:    "example.com/org/component",
				Version: "1.0.0",
			},
		}

		errList := test(conf)
		Expect(errList).To(BeEmpty())
	})

	It("should fail if root component name is missing", func() {
		conf := &v1alpha1.OCMConfig{
			Repositories: []string{"https://example.com/repo"},
			RootComponent: v1alpha1.OCMComponent{
				Name:    "", // missing name
				Version: "1.0.0",
			},
		}

		errList := test(conf)
		Expect(errList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
			"Type":  Equal(field.ErrorTypeRequired),
			"Field": Equal(baseFldPath.Child("rootComponent.name").String()),
		}))))
	})

	It("should fail if root component name is unqualified", func() {
		conf := &v1alpha1.OCMConfig{
			Repositories: []string{"https://example.com/repo"},
			RootComponent: v1alpha1.OCMComponent{
				Name:    "component", // unqualified name
				Version: "1.0.0",
			},
		}

		errList := test(conf)
		Expect(errList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
			"Type":     Equal(field.ErrorTypeInvalid),
			"Field":    Equal(baseFldPath.Child("rootComponent.name").String()),
			"BadValue": Equal("component"),
		}))))
	})

	It("should fail if root component version is missing", func() {
		conf := &v1alpha1.OCMConfig{
			Repositories: []string{"https://example.com/repo"},
			RootComponent: v1alpha1.OCMComponent{
				Name:    "example.com/org/component",
				Version: "", // missing version
			},
		}

		errList := test(conf)
		Expect(errList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
			"Type":  Equal(field.ErrorTypeRequired),
			"Field": Equal(baseFldPath.Child("rootComponent.version").String()),
		}))))
	})

	It("should pass with a valid root component digest", func() {
		conf := &v1alpha1.OCMConfig{
			Repositories: []string{"https://example.com/repo"},
			RootComponent: v1alpha1.OCMComponent{
				Name:    "example.com/org/component",
				Version: "1.0.0",
				Digest: &v1alpha1.OCMDigest{
					HashAlgorithm:          "SHA-256",
					NormalisationAlgorithm: "jsonNormalisation/v4alpha3",
					Value:                  "0123456789abcdef",
				},
			},
		}

		Expect(test(conf)).To(BeEmpty())
	})

	It("should fail with an invalid root component digest", func() {
		conf := &v1alpha1.OCMConfig{
			Repositories: []string{"https://example.com/repo"},
			RootComponent: v1alpha1.OCMComponent{
				Name:    "example.com/org/component",
				Version: "1.0.0",
				Digest:  &v1alpha1.OCMDigest{HashAlgorithm: "MD5", Value: "not-hex"},
			},
		}

		errList := test(conf)
		Expect(errList).To(ConsistOf(
			PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":  Equal(field.ErrorTypeNotSupported),
				"Field": Equal(baseFldPath.Child("rootComponent.digest.hashAlgorithm").String()),
			})),
			PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":  Equal(field.ErrorTypeNotSupported),
				"Field": Equal(baseFldPath.Child("rootComponent.digest.normalisationAlgorithm").String()),
			})),
			PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":  Equal(field.ErrorTypeInvalid),
				"Field": Equal(baseFldPath.Child("rootComponent.digest.value").String()),
			})),
		))
	})

	It("should fail if no repositories are provided", func() {
		conf := &v1alpha1.OCMConfig{
			Repositories: []string{}, // empty repositories
			RootComponent: v1alpha1.OCMComponent{
				Name:    "example.com/org/component",
				Version: "1.0.0",
			},
		}

		errList := test(conf)
		Expect(errList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
			"Type":  Equal(field.ErrorTypeRequired),
			"Field": Equal(baseFldPath.Child("repositories").String()),
		}))))
	})

	It("should fail if a repository URL is invalid", func() {
		conf := &v1alpha1.OCMConfig{
			Repositories: []string{"invalid-url"},
			RootComponent: v1alpha1.OCMComponent{
				Name:    "example.com/org/component",
				Version: "1.0.0",
			},
		}

		errList := test(conf)
		Expect(errList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{
			"Type":     Equal(field.ErrorTypeInvalid),
			"Field":    Equal(baseFldPath.Child("repositories[0]").String()),
			"BadValue": Equal("invalid-url"),
		}))))
	})

	It("should fail with multiple invalid repositories", func() {
		conf := &v1alpha1.OCMConfig{
			Repositories: []string{"invalid-url", "another-invalid"},
			RootComponent: v1alpha1.OCMComponent{
				Name:    "example.com/org/component",
				Version: "1.0.0",
			},
		}

		errList := test(conf)
		Expect(errList).To(ConsistOf(
			PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":     Equal(field.ErrorTypeInvalid),
				"Field":    Equal(baseFldPath.Child("repositories[0]").String()),
				"BadValue": Equal("invalid-url"),
			})),
			PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":     Equal(field.ErrorTypeInvalid),
				"Field":    Equal(baseFldPath.Child("repositories[1]").String()),
				"BadValue": Equal("another-invalid"),
			})),
		))
	})
}
