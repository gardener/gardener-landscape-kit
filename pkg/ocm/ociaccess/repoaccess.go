// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package ociaccess

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/go-logr/logr"
	"github.com/oras-project/oras-go/v3/registry/remote/auth"
	"github.com/oras-project/oras-go/v3/registry/remote/credentials"
	"github.com/oras-project/oras-go/v3/registry/remote/retry"
	"k8s.io/component-base/version"
	descriptorruntime "ocm.software/open-component-model/bindings/go/descriptor/runtime"
	descriptorv2 "ocm.software/open-component-model/bindings/go/descriptor/v2"
	"ocm.software/open-component-model/bindings/go/oci"
	urlresolver "ocm.software/open-component-model/bindings/go/oci/resolver/url"
	ocmoci "ocm.software/open-component-model/bindings/go/oci/spec/access"
	ocmruntime "ocm.software/open-component-model/bindings/go/runtime"
)

// TODO(LucaBernstein): Remove the legacy credential env vars after three GLK minor versions (v0.13).
const (
	// OCIRegUsernameEnvKey is the environment variable for the OCI registry username.
	OCIRegUsernameEnvKey = "GLK_OCI_REG_USERNAME"
	// OCIRegPasswordEnvKey is the environment variable for the OCI registry password or token.
	OCIRegPasswordEnvKey = "GLK_OCI_REG_PASSWORD" // #nosec: G101 -- just the env var name, not the value

	userAgentPrefix = "gardener-landscape-kit/"
)

// DefaultScheme is the scheme used by RepoAccess.
var DefaultScheme = ocmruntime.NewScheme()

func init() {
	ocmoci.MustAddToScheme(DefaultScheme)
	descriptorv2.MustAddToScheme(DefaultScheme)
	DefaultScheme.MustRegisterWithAlias(&RelativeOciReference{}, ocmruntime.Type{Name: RelativeOciReferenceTypeName})
}

// RepoAccess provides access to an OCI repository, allowing retrieval of component versions.
type RepoAccess struct {
	Name          string
	RepositoryURL string
	repo          *oci.Repository
	logOutput     *bytes.Buffer
}

// NewRepoAccess creates a new RepoAccess instance for accessing an OCI repository.
// The repositoryURL must use the scheme oci://.
func NewRepoAccess(repositoryURL string) (*RepoAccess, error) {
	client, err := NewAuthClient(logr.FromSlogHandler(slog.Default().Handler()))
	if err != nil {
		return nil, err
	}
	return NewRepoAccessWithClient(repositoryURL, client)
}

// NewRepoAccessWithClient creates repository access using a shared authentication client.
func NewRepoAccessWithClient(repositoryURL string, client *auth.Client) (*RepoAccess, error) {
	parts := strings.SplitN(repositoryURL, "://", 2)
	if len(parts) != 2 || parts[0] != "oci" {
		return nil, fmt.Errorf("invalid repository URL %q, expected format oci://<repository>", repositoryURL)
	}
	resolver, err := urlresolver.New(urlresolver.WithBaseURL(parts[1]))
	if err != nil {
		return nil, fmt.Errorf("failed to create URL resolver: %w", err)
	}

	resolver.SetClient(client)

	logOutput := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logOutput, &slog.HandlerOptions{Level: slog.LevelInfo}))
	repo, err := oci.NewRepository(oci.WithResolver(resolver), oci.WithScheme(DefaultScheme), oci.WithLogger(logger))
	if err != nil {
		return nil, fmt.Errorf("failed on NewRepository: %w", err)
	}

	return &RepoAccess{
		RepositoryURL: repositoryURL,
		repo:          repo,
		logOutput:     logOutput,
	}, nil
}

// AddComponentVersion adds (pushes) a component version to the repository.
func (r *RepoAccess) AddComponentVersion(ctx context.Context, descriptor *descriptorruntime.Descriptor) error {
	r.logOutput.Reset()
	if err := r.repo.AddComponentVersion(ctx, descriptor); err != nil {
		return fmt.Errorf("failed to add component version %s:%s to repository %s: %w",
			descriptor.Component.Name, descriptor.Component.Version, r.RepositoryURL, err)
	}
	return nil
}

// GetComponentVersion retrieves the component descriptor for a specific component version from the repository.
func (r *RepoAccess) GetComponentVersion(ctx context.Context, component, version string) (*descriptorruntime.Descriptor, error) {
	r.logOutput.Reset()
	descriptor, err := r.repo.GetComponentVersion(ctx, component, version)
	if err != nil {
		return nil, fmt.Errorf("failed to get component version %s:%s from repository %s: %w", component, version, r.RepositoryURL, err)
	}
	return descriptor, nil
}

// GetLocalResource retrieves a local resource for a specific component version and identity from the repository.
func (r *RepoAccess) GetLocalResource(ctx context.Context, component, version string, identity map[string]string) ([]byte, error) {
	r.logOutput.Reset()
	blob, _, err := r.repo.GetLocalResource(ctx, component, version, identity)
	if err != nil {
		return nil, fmt.Errorf("failed to get local resource for component version %s:%s from repository %s: %w", component, version, r.RepositoryURL, err)
	}
	reader, err := blob.ReadCloser()
	if err != nil {
		return nil, fmt.Errorf("failed to get read closer for blob: %w", err)
	}
	buf := &bytes.Buffer{}
	_, err = buf.ReadFrom(reader)
	if err != nil {
		return nil, fmt.Errorf("failed to read blob data: %w", err)
	}
	if err := reader.Close(); err != nil {
		return nil, fmt.Errorf("failed to close blob reader: %w", err)
	}
	return buf.Bytes(), nil
}

// LocalBlobs represents a mapping from resource identifiers to their corresponding blob data.
type LocalBlobs map[NameVersionType][]byte

// FindComponentVersionResult encapsulates the result of searching for a component version across multiple repositories,
// including the descriptor, any local blobs found, and the repository URL where it was found.
type FindComponentVersionResult struct {
	// Descriptor is the runtime descriptor of the resolved component version.
	Descriptor *descriptorruntime.Descriptor
	// LocalBlobs holds the bytes of any local-blob resources requested via localBlobResourceTypes,
	// keyed by name/version/type. Nil if none were requested or found.
	LocalBlobs LocalBlobs
	// RepositoryHost is host of the repository where the component was found.
	RepositoryHost string
}

// FindComponentVersion searches for a specific component version across multiple repositories.
// It returns a result containing the descriptor, any local blobs found for the specified
// localBlobResourceTypes, and the (normalized) repository URL where the component was found.
func FindComponentVersion(
	ctx context.Context,
	log logr.Logger,
	repos []*RepoAccess,
	component, version string,
	localBlobResourceTypes ...string,
) (*FindComponentVersionResult, error) {
	logOutputs := &bytes.Buffer{}
	var errs []error
	for _, repo := range repos {
		descriptor, err := repo.GetComponentVersion(ctx, component, version)
		if err == nil {
			// Collect local blobs if requested.
			repoLocalBlobs, err := loadLocalBlobs(ctx, repo, descriptor, localBlobResourceTypes...)
			if err != nil {
				return nil, fmt.Errorf("failed to load local blobs for component version %s:%s from repository %s: %w", component, version, repo.RepositoryURL, err)
			}
			host, err := hostFromURL(repo.RepositoryURL)
			if err != nil {
				return nil, err
			}
			return &FindComponentVersionResult{
				Descriptor:     descriptor,
				LocalBlobs:     repoLocalBlobs,
				RepositoryHost: host,
			}, nil
		}
		errs = append(errs, fmt.Errorf("repository %s: %w", repo.RepositoryURL, err))
		logOutputs.Write(repo.logOutput.Bytes())
	}
	log.Info("Failed to find component version in any repository", "component", component, "version", version, "details", logOutputs.String())
	return nil, fmt.Errorf("component version %s:%s not found in any repository: %s", component, version, errors.Join(errs...))
}

// NameVersionType represents the identity of a resource with its name, version, and type.
type NameVersionType struct {
	Name    string
	Version string
	Type    string
}

func hostFromURL(repoURL string) (string, error) {
	u, err := url.ParseRequestURI(repoURL)
	if err != nil {
		return "", fmt.Errorf("failed to extract hostname from repository URL %q: %w", repoURL, err)
	}
	if u.Host == "" {
		return "", fmt.Errorf("repository URL %q has no host", repoURL)
	}
	return u.Host, nil
}

func loadLocalBlobs(ctx context.Context, repo *RepoAccess, descriptor *descriptorruntime.Descriptor, localBlobResourceTypes ...string) (map[NameVersionType][]byte, error) {
	if len(localBlobResourceTypes) == 0 {
		return nil, nil
	}
	localBlobs := make(map[NameVersionType][]byte)
	for _, res := range descriptor.Component.Resources {
		if !slices.Contains(localBlobResourceTypes, res.Type) {
			continue
		}
		data, err := repo.GetLocalResource(ctx, descriptor.Component.Name, descriptor.Component.Version, res.ToIdentity())
		if err != nil {
			return nil, fmt.Errorf("failed to get local blob for resource %s of type %s: %w", res.Name, res.Type, err)
		}
		localBlobs[ResourceToBlobKey(res)] = data
	}
	return localBlobs, nil
}

// ResourceToBlobKey converts a resource to a NameVersionType key.
func ResourceToBlobKey(res descriptorruntime.Resource) NameVersionType {
	return NameVersionType{
		Name:    res.Name,
		Version: res.Version,
		Type:    res.Type,
	}
}

// CreateAuthClient creates an authenticated client for accessing OCI repositories.
func CreateAuthClient(address, username, password string) *auth.Client {
	url, err := ocmruntime.ParseURLAndAllowNoScheme(address)
	if err != nil {
		panic(fmt.Sprintf("invalid address %q: %v", address, err))
	}
	return &auth.Client{
		Client: retry.DefaultClient,
		Header: http.Header{
			"User-Agent": []string{userAgentPrefix + version.Get().GitVersion},
		},
		Cache: auth.NewCache(),
		CredentialFunc: credentials.StaticCredentialFunc(url.Host, credentials.Credential{
			Username: username,
			Password: password,
		}),
	}
}
