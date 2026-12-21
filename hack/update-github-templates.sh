#!/usr/bin/env bash
#
# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

set -o errexit
set -o nounset
set -o pipefail

SCRIPT_DIR="$(dirname "${BASH_SOURCE[0]}")"

mkdir -p "${SCRIPT_DIR}/../.github" "${SCRIPT_DIR}/../.github/ISSUE_TEMPLATE"

while IFS= read -r -d '' file; do
  sed \
    -e 's/operating Gardener/working with Gardener-Landscape-Kit/g' \
    -e 's/to the Gardener project/for Gardener-Landscape-Kit/g' \
    -e 's/to Gardener/to Gardener-Landscape-Kit/g' \
    -e 's/- Gardener version:/- Gardener version (if relevant):\n- Gardener-Landscape-Kit version:/g' \
    "$file" \
    > "${SCRIPT_DIR}/../.github/${file#*.github/}"
done < <(find "${GARDENER_HACK_DIR}/../.github" -name '*.md' -print0)
