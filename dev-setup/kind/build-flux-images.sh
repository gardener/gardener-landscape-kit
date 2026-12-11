#!/usr/bin/env bash

# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

set -o errexit
set -o nounset
set -o pipefail

source "$(dirname "${BASH_SOURCE[0]}")/common.sh"

components_file="${GLK_BASE_REPO_PATH}/components.yaml"
short_sha=$(git -C "$REPO_ROOT" rev-parse --short HEAD)
images=$(yq '.images[] | .name + "\t" + .repository + "\t" + .tag' "$REPO_ROOT/hack/flux/components-flux-upstream.yaml")

while IFS=$'\t' read -r controller upstream_repository upstream_tag; do
  target=static
  if [ "$controller" == "kustomize-controller" ]; then
    target=kustomize
  fi
  repository="${REGISTRY_HOSTNAME}:6001/flux/${controller}"
  tag="${upstream_tag}-e2e.${short_sha}"

  echo "> Building and pushing e2e Flux image ${repository}:${tag}"
  docker build --pull --target "$target" \
    --build-arg "FLUX_IMAGE=${upstream_repository}:${upstream_tag}" \
    --build-arg "CONTROLLER=${controller}" \
    --tag "${repository}:${tag}" --file "$REPO_ROOT/hack/flux/Dockerfile" "$REPO_ROOT"
  docker push "${repository}:${tag}"

  # Commit overrides to the test base repo so subsequent landscape regeneration keeps using the rebuilt images.
  controller="$controller" repository="$repository" tag="$tag" yq -i '
    (.components[] | select(.name == "github.com/gardener/gardener-landscape-kit")).imageVectorOverwrite.images +=
      [{"name": env(controller), "repository": env(repository), "tag": env(tag)}]
  ' "$components_file"
done <<< "$images"
