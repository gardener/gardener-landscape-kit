#!/usr/bin/env bash
#
# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

set -e

operation="${1:-check}"

echo "> ${operation} Skaffold Dependencies"

bash "${GARDENER_HACK_DIR}"/check-skaffold-deps-for-binary.sh "$operation" --skaffold-file "dev-setup/skaffold.yaml" --binary "gardener-landscape-kit" --skaffold-config gardener-landscape-kit
