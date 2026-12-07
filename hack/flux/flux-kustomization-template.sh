#!/usr/bin/env bash

# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

# Flux exports an unquoted path containing our placeholder. Quote after template
# rendering, not at export time, so YAML-significant repository paths remain safe.
sed -e 's|kind: GitRepository|kind: {{ .sourceKind }}|g' \
    -e 's|^  path: .*|  path: {{ printf "./%s" .flux_path \| quote }}|'
