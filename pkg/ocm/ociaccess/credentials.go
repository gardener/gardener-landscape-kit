// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package ociaccess

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"sync"

	"github.com/go-logr/logr"
	"github.com/oras-project/oras-go/v3/registry/remote"
	"github.com/oras-project/oras-go/v3/registry/remote/auth"
	"github.com/oras-project/oras-go/v3/registry/remote/credentials"
	"github.com/oras-project/oras-go/v3/registry/remote/properties"
	"github.com/oras-project/oras-go/v3/registry/remote/retry"
	"k8s.io/component-base/version"
)

// NewAuthClient creates a client using Docker credentials with a legacy env-var fallback.
func NewAuthClient(log logr.Logger) (*auth.Client, error) {
	store, err := credentials.NewStoreFromDocker(credentials.StoreOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to load Docker credentials: %w", err)
	}
	legacy := credentials.Credential{
		Username: os.Getenv(OCIRegUsernameEnvKey),
		Password: os.Getenv(OCIRegPasswordEnvKey),
	}
	return &auth.Client{
		Client:         retry.DefaultClient,
		Header:         http.Header{"User-Agent": {userAgentPrefix + version.Get().GitVersion}},
		Cache:          auth.NewCache(),
		CredentialFunc: cachedDockerCredentials(log, store, legacy),
	}, nil
}

func cachedDockerCredentials(log logr.Logger, store credentials.Getter, legacy credentials.Credential) credentials.CredentialFunc {
	var mu sync.Mutex
	cache := make(map[string]credentials.Credential)
	legacyWarned := false
	return func(ctx context.Context, resource properties.Resource) (credentials.Credential, error) {
		host := remote.ServerAddressFromHostname(resource.Host())
		if host == "" {
			return credentials.EmptyCredential, nil
		}
		// Serialize helper execution and reuse credentials across repositories for this invocation.
		mu.Lock()
		defer mu.Unlock()
		if err := ctx.Err(); err != nil {
			return credentials.EmptyCredential, err
		}
		if cred, ok := cache[host]; ok {
			return cred, nil
		}
		cred, err := store.Get(ctx, host)
		if ctx.Err() != nil {
			return credentials.EmptyCredential, ctx.Err()
		}
		if err != nil {
			log.Info("Warning: Docker credential lookup failed; trying legacy credentials or anonymous access", "registry", host, "error", err)
			cred = credentials.EmptyCredential
		}
		if cred == credentials.EmptyCredential && legacy.Username != "" && legacy.Password != "" {
			cred = legacy
			if !legacyWarned {
				log.Info("Warning: GLK_OCI_REG_USERNAME and GLK_OCI_REG_PASSWORD are deprecated; configure Docker credentials instead")
				legacyWarned = true
			}
		}
		cache[host] = cred
		return cred, nil
	}
}
