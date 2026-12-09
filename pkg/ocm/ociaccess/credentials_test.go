// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package ociaccess

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/go-logr/logr"
	. "github.com/onsi/gomega"
	"github.com/oras-project/oras-go/v3/registry/remote/auth"
	"github.com/oras-project/oras-go/v3/registry/remote/credentials"
	"github.com/oras-project/oras-go/v3/registry/remote/properties"
)

func dockerTestConfig(t *testing.T, config string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	t.Setenv("PATH", dir)
	t.Setenv(OCIRegUsernameEnvKey, "")
	t.Setenv(OCIRegPasswordEnvKey, "")
	if config != "" {
		NewWithT(t).Expect(os.WriteFile(filepath.Join(dir, "config.json"), []byte(config), 0600)).To(Succeed())
	}
	return dir
}

func testAuthClient(t *testing.T) *auth.Client {
	t.Helper()
	client, err := NewAuthClient(logr.Discard())
	NewWithT(t).Expect(err).NotTo(HaveOccurred())
	return client
}

func testCredential(t *testing.T, client *auth.Client, registry string) credentials.Credential {
	t.Helper()
	cred, err := client.CredentialFunc(t.Context(), properties.Resource{Registry: registry, Path: "ocm/component-descriptors/example.com/component"})
	NewWithT(t).Expect(err).NotTo(HaveOccurred())
	return cred
}

func TestDockerAuths(t *testing.T) {
	dockerTestConfig(t, `{"auths": {
		"registry-a.example": {"auth": "YWxpY2U6cGFzcy1h"},
		"https://registry-b.example:5000/": {"username": "bob", "password": "pass-b"},
		"https://index.docker.io/v1/": {"auth": "aHViOnBhc3M="},
		"token.example": {"identitytoken": "refresh", "registrytoken": "access"}
	}}`)
	client := testAuthClient(t)
	g := NewWithT(t)
	g.Expect(testCredential(t, client, "registry-a.example")).To(Equal(credentials.Credential{Username: "alice", Password: "pass-a"}))
	g.Expect(testCredential(t, client, "registry-b.example:5000")).To(Equal(credentials.Credential{Username: "bob", Password: "pass-b"}))
	for _, host := range []string{"docker.io", "registry-1.docker.io"} {
		g.Expect(testCredential(t, client, host)).To(Equal(credentials.Credential{Username: "hub", Password: "pass"}))
	}
	g.Expect(testCredential(t, client, "token.example")).To(Equal(credentials.Credential{RefreshToken: "refresh", AccessToken: "access"}))
	g.Expect(testCredential(t, client, "unknown.example")).To(Equal(credentials.EmptyCredential))
}

func TestLegacyCredentialFallback(t *testing.T) {
	for _, tc := range []struct {
		name, username, password string
		want                     credentials.Credential
	}{
		{"complete", "legacy", "secret", credentials.Credential{Username: "legacy", Password: "secret"}},
		{"username only", "legacy", "", credentials.EmptyCredential},
		{"password only", "", "secret", credentials.EmptyCredential},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dockerTestConfig(t, `{"auths":{"configured.example":{"username":"docker","password":"docker-secret"}}}`)
			t.Setenv(OCIRegUsernameEnvKey, tc.username)
			t.Setenv(OCIRegPasswordEnvKey, tc.password)
			client := testAuthClient(t)
			g := NewWithT(t)
			g.Expect(testCredential(t, client, "configured.example")).To(Equal(credentials.Credential{Username: "docker", Password: "docker-secret"}))
			g.Expect(testCredential(t, client, "unconfigured.example")).To(Equal(tc.want))
		})
	}
}

func TestDockerConfigDiscovery(t *testing.T) {
	t.Run("missing config permits anonymous access", func(t *testing.T) {
		dockerTestConfig(t, "")
		NewWithT(t).Expect(testCredential(t, testAuthClient(t), "registry.example")).To(Equal(credentials.EmptyCredential))
	})
	t.Run("home directory fallback", func(t *testing.T) {
		dir := dockerTestConfig(t, `{"auths":{"registry.example":{"username":"home","password":"secret"}}}`)
		home := t.TempDir()
		NewWithT(t).Expect(os.Rename(dir, filepath.Join(home, ".docker"))).To(Succeed())
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("DOCKER_CONFIG", "")
		NewWithT(t).Expect(testCredential(t, testAuthClient(t), "registry.example").Username).To(Equal("home"))
	})
	t.Run("malformed config returns an error", func(t *testing.T) {
		dockerTestConfig(t, `{invalid`)
		_, err := NewAuthClient(logr.Discard())
		NewWithT(t).Expect(err).To(HaveOccurred())
	})
}

func writeCredentialHelper(t *testing.T, dir, suffix, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("test credential helpers use POSIX shell scripts")
	}
	NewWithT(t).Expect(os.WriteFile(filepath.Join(dir, "docker-credential-"+suffix), []byte("#!/bin/sh\n"+script), 0700)).To(Succeed())
}

func TestDockerCredentialHelpers(t *testing.T) {
	dir := dockerTestConfig(t, `{
		"credHelpers":{"registry-a.example":"specific"},
		"credsStore":"global",
		"auths":{"registry-a.example":{"username":"ignored","password":"ignored"}}
	}`)
	t.Setenv("HELPER_CALLS", filepath.Join(dir, "calls"))
	for _, suffix := range []string{"specific", "global"} {
		writeCredentialHelper(t, dir, suffix, `test "$1" = get || exit 1
host=$(/bin/cat)
echo "$host" >> "$HELPER_CALLS"
printf '{"Username":"`+suffix+`","Secret":"%s"}' "$host"
`)
	}
	client := testAuthClient(t)
	var wg sync.WaitGroup
	results := make(chan credentials.Credential, 20)
	errs := make(chan error, 20)
	for range 20 {
		wg.Go(func() {
			cred, err := client.CredentialFunc(t.Context(), properties.Resource{Registry: "registry-a.example", Path: "a/b/c"})
			results <- cred
			errs <- err
		})
	}
	wg.Wait()
	close(results)
	close(errs)
	g := NewWithT(t)
	for err := range errs {
		g.Expect(err).NotTo(HaveOccurred())
	}
	for cred := range results {
		g.Expect(cred).To(Equal(credentials.Credential{Username: "specific", Password: "registry-a.example"}))
	}
	g.Expect(testCredential(t, client, "registry-b.example")).To(Equal(credentials.Credential{Username: "global", Password: "registry-b.example"}))
	calls, err := os.ReadFile(filepath.Join(dir, "calls"))
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(string(calls)).To(Equal("registry-a.example\nregistry-b.example\n"))
}

func TestDockerHelperFailure(t *testing.T) {
	for _, tc := range []struct{ name, script string }{
		{"missing binary", ""},
		{"helper error", "echo 'login expired'\nexit 1\n"},
		{"invalid response", "echo 'not JSON'\n"},
		{"credentials absent", "echo 'credentials not found in native keychain'\nexit 1\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := dockerTestConfig(t, `{"credHelpers":{"registry.example":"broken"}}`)
			if tc.script != "" {
				writeCredentialHelper(t, dir, "broken", tc.script)
			}
			NewWithT(t).Expect(testCredential(t, testAuthClient(t), "registry.example")).To(Equal(credentials.EmptyCredential))
			t.Setenv(OCIRegUsernameEnvKey, "legacy")
			t.Setenv(OCIRegPasswordEnvKey, "secret")
			NewWithT(t).Expect(testCredential(t, testAuthClient(t), "registry.example")).To(Equal(credentials.Credential{Username: "legacy", Password: "secret"}))
		})
	}
}

func TestCredentialLookupCancellation(t *testing.T) {
	dockerTestConfig(t, "")
	client := testAuthClient(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := client.CredentialFunc(ctx, properties.Resource{Registry: "registry.example"})
	NewWithT(t).Expect(err).To(MatchError(context.Canceled))
}

func TestDockerCredentialsAuthenticateRequests(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		username, password, ok := r.BasicAuth()
		if !ok || username != "docker" || password != "secret" {
			w.Header().Set("WWW-Authenticate", `Basic realm="registry"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	host := strings.TrimPrefix(server.URL, "https://")
	dockerTestConfig(t, `{"auths":{"`+host+`":{"username":"docker","password":"secret"}}}`)
	client := testAuthClient(t)
	client.Client = server.Client()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/v2/example/manifests/latest", nil)
	g := NewWithT(t)
	g.Expect(err).NotTo(HaveOccurred())
	response, err := client.Do(request)
	g.Expect(err).NotTo(HaveOccurred())
	defer response.Body.Close()
	g.Expect(response.StatusCode).To(Equal(http.StatusOK))
}
