# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

# Use a specific Go toolchain version to ensure consistent builds across different environments.
# renovate: datasource=golang-version depName=go
export GOTOOLCHAIN = go1.27.5
# $(GOTOOLCHAIN) is exported, but exported make variables are not propagated into the environment of $(shell ...) sub-shells.
# By exporting it explicitly in the SHELL command, it becomes available also in sub-shells.
SHELL=/usr/bin/env GOTOOLCHAIN=$(GOTOOLCHAIN) bash -o pipefail

NAME                     := gardener-landscape-kit
VERSION                  := $(shell cat VERSION)
EFFECTIVE_VERSION        := $(VERSION)-$(shell git rev-parse HEAD)
REPO_ROOT                := $(shell dirname $(realpath $(lastword $(MAKEFILE_LIST))))
HACK_DIR                 := $(REPO_ROOT)/hack
ENSURE_GARDENER_MOD      := $(shell go get github.com/gardener/gardener@$$(go list -m -f "{{.Version}}" github.com/gardener/gardener))
ENSURE_GARDENER_HACK_MOD := $(shell go get github.com/gardener/gardener/hack/tools@$$(go list -m -f "{{.Version}}" github.com/gardener/gardener/hack/tools))
GARDENER_HACK_DIR        := $(shell go list -m -f "{{.Dir}}" github.com/gardener/gardener)/hack
BUILD_DATE               ?= $(shell date -u '+%Y-%m-%dT%H:%M:%SZ')
IMAGE_REGISTRY           ?= europe-docker.pkg.dev/gardener-project/snapshots/gardener/gardener-landscape-kit
TARGET_PLATFORMS         ?= linux/$(shell go env GOARCH)

export VERSION
export LD_FLAGS              = $(shell bash $(GARDENER_HACK_DIR)/get-build-ld-flags.sh k8s.io/component-base $(REPO_ROOT)/VERSION $(NAME) $(BUILD_DATE))
export SKAFFOLD_DEFAULT_REPO = glk-registry.local.gardener.cloud:6001
export SKAFFOLD_PUSH         = true

#########################################
# Tools                                 #
#########################################

TOOLS_DIR := $(HACK_DIR)/tools
include $(GARDENER_HACK_DIR)/tools.mk
include $(HACK_DIR)/tools.mk

#########################################
# Targets                               #
#########################################

BUILD_OUTPUT_FILE ?= ./dev/
BUILD_PACKAGES    ?= ./cmd/...

.PHONY: build
build:
	@LD_FLAGS="$(LD_FLAGS)" EFFECTIVE_VERSION=$(EFFECTIVE_VERSION) bash $(GARDENER_HACK_DIR)/build.sh -o $(BUILD_OUTPUT_FILE) $(BUILD_PACKAGES)

.PHONY: install
install:
	@LD_FLAGS=$(LD_FLAGS) bash $(GARDENER_HACK_DIR)/install.sh ./cmd/...

.PHONY: docker-images
docker-images:
	@echo "Building docker images with version and tag $(EFFECTIVE_VERSION) for target platforms $(TARGET_PLATFORMS)"
	@docker build --build-arg EFFECTIVE_VERSION=$(EFFECTIVE_VERSION) --platform $(TARGET_PLATFORMS) -t $(IMAGE_REGISTRY):$(EFFECTIVE_VERSION) -t $(IMAGE_REGISTRY):latest -f Dockerfile --target gardener-landscape-kit .

.PHONY: tidy
tidy:
	@go mod tidy

.PHONY: format
format: $(GOIMPORTS) $(GOIMPORTSREVISER)
	@bash $(GARDENER_HACK_DIR)/format.sh ./cmd ./pkg ./test ./hack/tools

tools-for-generate: $(CRD_REF_DOCS)
	@go mod download

.PHONY: sync-glk-version
sync-glk-version:
	@$(HACK_DIR)/sync-glk-version.sh

.PHONY: generate
generate: sync-glk-version tools-for-generate $(GOIMPORTS) $(FLUX_CLI) $(YQ)
	@go run $(HACK_DIR)/tools/register-migrations $(REPO_ROOT)
	@REPO_ROOT=$(REPO_ROOT) GARDENER_HACK_DIR=$(GARDENER_HACK_DIR) bash $(GARDENER_HACK_DIR)/generate-sequential.sh ./componentvector/... ./pkg/...
	@REPO_ROOT=$(REPO_ROOT) GARDENER_HACK_DIR=$(GARDENER_HACK_DIR) $(HACK_DIR)/update-codegen.sh
	@GARDENER_HACK_DIR=$(GARDENER_HACK_DIR) $(HACK_DIR)/update-github-templates.sh
	@ARRAY_KEY=matchPackageNames NEEDLE='// GENERATOR-PIN' GARDENER_HACK_DIR=$(GARDENER_HACK_DIR) RENOVATE_CONFIG=$(REPO_ROOT)/.github/renovate.json5 bash $(GARDENER_HACK_DIR)/generate-renovate-ignore-deps.sh
	@go run $(HACK_DIR)/tools/example-components-generator -file $(REPO_ROOT)/example/20-componentconfig-glk.yaml
	@GARDENER_HACK_DIR=$(GARDENER_HACK_DIR) hack/skaffold-deps.sh update
	$(MAKE) format

.PHONY: prepare-release
prepare-release: sync-glk-version

.PHONY: check
check: $(GOIMPORTS) $(GOLANGCI_LINT) $(YQ)
	@REPO_ROOT=$(REPO_ROOT) bash $(GARDENER_HACK_DIR)/check.sh --golangci-lint-config=./.golangci.yaml ./cmd/... ./pkg/... ./hack/tools/...
	@GARDENER_HACK_DIR=$(GARDENER_HACK_DIR) hack/skaffold-deps.sh check
	@hack/check-component-yaml.sh
	@bash hack/test-glk-image-pin.sh

.PHONY: update-skaffold-deps
update-skaffold-deps:
	@GARDENER_HACK_DIR=$(GARDENER_HACK_DIR) hack/skaffold-deps.sh update

.PHONY: check-generate
check-generate:
	@bash $(GARDENER_HACK_DIR)/check-generate.sh $(REPO_ROOT)

.PHONY: clean
clean:
	@bash $(GARDENER_HACK_DIR)/clean.sh ./pkg/...

.PHONY: sast
sast: $(GOSEC)
	@HACK_DIR=$(HACK_DIR) GARDENER_HACK_DIR=$(GARDENER_HACK_DIR) bash $(HACK_DIR)/sast.sh --exclude-dirs hack,dev

.PHONY: sast-report
sast-report: $(GOSEC)
	@[ "$$(go version $(GOSEC) | awk '{print $$2}')" = "$(GOTOOLCHAIN)" ] || { rm -f $(GOSEC); $(MAKE) $(GOSEC); } # TODO(LucaBernstein): Remove this force-rebuild of gosec once g/g includes the Go version a tool was built with in the version file.
	@HACK_DIR=$(HACK_DIR) GARDENER_HACK_DIR=$(GARDENER_HACK_DIR) bash $(HACK_DIR)/sast.sh --exclude-dirs hack,dev --gosec-report true

.PHONY: test
test:
	@bash $(GARDENER_HACK_DIR)/test.sh ./cmd/... ./pkg/...

.PHONY: test-cov
test-cov:
	@bash $(GARDENER_HACK_DIR)/test-cover.sh ./cmd/... ./pkg/...

.PHONY: test-clean
test-clean:
	@bash $(GARDENER_HACK_DIR)/test-cover-clean.sh

.PHONY: verify
verify: check format test sast

.PHONY: verify-extended
verify-extended: check-generate check format test-cov sast-report

.PHONY: generate-ocm-testdata
generate-ocm-testdata:
	@go run $(HACK_DIR)/tools/ocm-testdata-generator -config $(REPO_ROOT)/pkg/ocm/components/testdata/config.yaml

.PHONY: git-server-up
git-server-up: $(YQ)
	@bash $(REPO_ROOT)/dev-setup/git-server/git-server-up.sh

.PHONY: git-server-down
git-server-down:
	@bash $(REPO_ROOT)/dev-setup/git-server/git-server-down.sh

.PHONY: infra-up
infra-up:
	@$(REPO_ROOT)/dev-setup/infra.sh up

.PHONY: infra-down
infra-down:
	@$(REPO_ROOT)/dev-setup/infra.sh down

.PHONY: kind-up ## create single kind cluster for hosting glk and runtime
kind-up: $(KIND) $(KUBECTL) $(HELM)
	@$(REPO_ROOT)/dev-setup/kind/kind-setup-loopback-devices.sh
	@$(REPO_ROOT)/dev-setup/kind/kind-create-cluster.sh single
	@$(MAKE) infra-up git-server-up

.PHONY: kind-down
kind-down: git-server-down infra-down $(KIND) $(KUBECTL)
	@$(REPO_ROOT)/dev-setup/kind/kind-delete-cluster.sh single

.PHONY: cleanup-local-registry-ca ## remove the GLK registry CA from the OS trust store
cleanup-local-registry-ca:
	@$(REPO_ROOT)/dev-setup/infra.sh cleanup-registry-ca

#########################################
# E2E Tests                             #
#########################################

KIND_LOCAL_KUBECONFIG ?= $(REPO_ROOT)/dev/kind-glk-single-kubeconfig.yaml
PARALLEL_E2E_TESTS    ?= 5

ifndef ARTIFACTS
	export ARTIFACTS=/tmp/artifacts
endif

e2e-prepare: export BUILD_OUTPUT_FILE=$(TOOLS_BIN_DIR)
e2e-prepare: export SOURCE_DIGEST=$(shell find $(shell yq '.build.artifacts[0].ko.dependencies.paths[]' $(REPO_ROOT)/dev-setup/skaffold.yaml | tr '\n' ' ') -type f | sort | xargs sha256sum | sha256sum | cut -c1-8)
e2e-prepare: export LD_FLAGS=$(shell EFFECTIVE_VERSION=$(VERSION)-$(SOURCE_DIGEST) bash $(GARDENER_HACK_DIR)/get-build-ld-flags.sh k8s.io/component-base $(REPO_ROOT)/VERSION $(NAME) $(BUILD_DATE))

.PHONY: e2e-prepare
e2e-prepare: build $(SKAFFOLD) $(HELM) $(KUBECTL) $(YQ) $(GLK_PRETTIFY)
	@SKAFFOLD_FILENAME=$(REPO_ROOT)/dev-setup/skaffold.yaml skaffold build
	@$(REPO_ROOT)/dev-setup/git-repos/generate-repos.sh
	@$(REPO_ROOT)/dev-setup/kind/deploy-flux.sh
	@$(REPO_ROOT)/dev-setup/kind/build-and-add-provider-local.sh

.PHONY: e2e-cleanup
e2e-cleanup: kind-down
	@rm -rf $(REPO_ROOT)/dev/git-server
	@rm -rf $(REPO_ROOT)/dev/e2e

.PHONY: ci-e2e-kind
ci-e2e-kind:
	@GARDENER_HACK_DIR=$(GARDENER_HACK_DIR) $(HACK_DIR)/ci-e2e-kind.sh

.PHONY: test-e2e-local
test-e2e-local: $(GINKGO)
	@GARDENER_HACK_DIR=$(GARDENER_HACK_DIR) $(REPO_ROOT)/hack/test-e2e-local.sh --procs=$(PARALLEL_E2E_TESTS) --label-filter="default" ./test/e2e/...
