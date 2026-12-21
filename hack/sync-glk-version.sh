#!/usr/bin/env bash
#
# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

set -o errexit
set -o nounset
set -o pipefail

# This script syncs the gardener-landscape-kit component version in
# componentvector/components.yaml and componentRef.minVersion in any matching
# pkg/components/**/meta.yaml with the version specified in the VERSION file.
# If the component doesn't exist in components.yaml, it adds it as the first entry.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" &>/dev/null && pwd)"
REPO_ROOT="$(dirname "$SCRIPT_DIR")"
VERSION_FILE="$REPO_ROOT/VERSION"
COMPONENTS_FILE="$REPO_ROOT/componentvector/components.yaml"

# Read the VERSION file
if [[ ! -f "$VERSION_FILE" ]]; then
  echo "ERROR: VERSION file not found at $VERSION_FILE" >&2
  exit 1
fi

VERSION=$(cat "$VERSION_FILE" | tr -d '[:space:]')

if [[ -z "$VERSION" ]]; then
  echo "ERROR: VERSION file is empty" >&2
  exit 1
fi

# Check if components.yaml exists
if [[ ! -f "$COMPONENTS_FILE" ]]; then
  echo "ERROR: components.yaml not found at $COMPONENTS_FILE" >&2
  exit 1
fi

GLK_COMPONENT_NAME="github.com/gardener/gardener-landscape-kit"
REPO_URL="https://$GLK_COMPONENT_NAME"

# Check if the GLK component already exists in the file
if [[ $(yq eval '[.components[] | select(.name == "'"$GLK_COMPONENT_NAME"'")] | length' "$COMPONENTS_FILE") -gt 0 ]]; then
  # Component exists - update its version
  yq eval -i --indent 2 -c "(.components[] | select(.name == \"$GLK_COMPONENT_NAME\") | .version) = \"$VERSION\"" "$COMPONENTS_FILE"
  echo "Updated $GLK_COMPONENT_NAME component version to $VERSION"
else
  # Component doesn't exist - prepend it as the first entry
  yq eval -i --indent 2 -c ".components = [{\"name\": \"$GLK_COMPONENT_NAME\", \"sourceRepository\": \"$REPO_URL\", \"version\": \"$VERSION\"}] + .components" "$COMPONENTS_FILE"
  echo "Added $GLK_COMPONENT_NAME component with version $VERSION as first entry"
fi

# Sync componentRef.minVersion in component metadata files referencing GLK.
# Strip any pre-release or build metadata suffix (e.g. -dev) for the baseline version.
MIN_VERSION="${VERSION%%[-+]*}"
if [[ -z "$MIN_VERSION" ]]; then
  echo "ERROR: failed to derive baseline version from VERSION '$VERSION'" >&2
  exit 1
fi

while IFS= read -r meta_file; do
  if [[ $(yq eval '.componentRef.name // ""' "$meta_file") == "$GLK_COMPONENT_NAME" ]]; then
    yq eval -i --indent 2 "(.componentRef.minVersion) = \"$MIN_VERSION\"" "$meta_file"
    echo "Updated $GLK_COMPONENT_NAME componentRef.minVersion to $MIN_VERSION in ${meta_file#"$REPO_ROOT"/}"
  fi
done < <(find "$REPO_ROOT/pkg/components" -name meta.yaml | sort)
