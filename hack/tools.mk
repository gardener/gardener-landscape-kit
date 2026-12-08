# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

GLK_PRETTIFY        := $(TOOLS_BIN_DIR)/prettify

FLUX_CLI_IMAGE_TAG ?= $(shell grep -A2 'name: flux-cli' $(REPO_ROOT)/componentvector/components.yaml | sed -n 's/.*tag: //p')
FLUX_CLI_VERSION ?= $(firstword $(subst @, ,$(FLUX_CLI_IMAGE_TAG)))
GLK_PRETTIFY_VERSION = $(shell git rev-parse HEAD)

FLUX_CLI ?= $(TOOLS_DIR)/bin/$(SYSTEM_NAME)-$(SYSTEM_ARCH)/flux
.PHONY: flux-cli
flux-cli: $(FLUX_CLI)
$(FLUX_CLI): $(TOOLS_DIR) $(call tool_version_file,$(FLUX_CLI),$(subst :,-,$(FLUX_CLI_IMAGE_TAG)))
	@mkdir -p $(dir $(FLUX_CLI))
	@# Prefer a lightweight docker wrapper, but fall back to downloading the flux CLI binary when docker is unavailable.
	@# Note: the Renovate runner ships the docker binary but has no running daemon, so we probe for a reachable daemon
	@# (docker info) instead of merely checking for the binary (command -v docker).
	@if docker info >/dev/null 2>&1; then \
		printf '#!/usr/bin/env bash\nset -e\ndocker run --rm -v "$(REPO_ROOT):$(REPO_ROOT)" ghcr.io/fluxcd/flux-cli:$(FLUX_CLI_IMAGE_TAG) "$$@"\n' > $(FLUX_CLI); \
		chmod +x $(FLUX_CLI); \
	else \
		curl -Lo $(FLUX_CLI).tar.gz https://github.com/fluxcd/flux2/releases/download/$(FLUX_CLI_VERSION)/flux_$(FLUX_CLI_VERSION:v%=%)_$(SYSTEM_NAME)_$(SYSTEM_ARCH).tar.gz; \
		tar -zxvf $(FLUX_CLI).tar.gz -C $(dir $(FLUX_CLI)) flux; \
		touch $(FLUX_CLI) && chmod +x $(FLUX_CLI) && rm $(FLUX_CLI).tar.gz; \
	fi

$(GLK_PRETTIFY): $(call tool_version_file,$(GLK_PRETTIFY),$(GLK_PRETTIFY_VERSION))
	GOBIN=$(abspath $(TOOLS_BIN_DIR)) go install ./hack/tools/prettify
