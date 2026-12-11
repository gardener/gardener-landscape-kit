#!/usr/bin/env bash
#
# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
work_dir=$(mktemp -d)
trap 'rm -rf "$work_dir"' EXIT

digest="sha256:$(printf 'a%.0s' {1..64})"
default_image_base="europe-docker.pkg.dev/gardener-project/public/gardener/gardener-landscape-kit"
components_file="$work_dir/components.yaml"
cat > "$components_file" <<EOF
components:
- name: github.com/gardener/gardener-landscape-kit
  sourceRepository: https://github.com/gardener/gardener-landscape-kit
  version: v1.2.3
  resources:
    gardener-landscape-kit:
      ociImage:
        ref: untrusted.example.com/glk:v1.2.3@${digest}
EOF

# Exercise the exact resolution and extraction scripts shipped in the composite action, without Docker/network access.
resolve_script="$work_dir/resolve.sh"
yq '.runs.steps[] | select(.id == "glk-version") | .run' "$repo_root/.github/actions/glk/action.yaml" > "$resolve_script"
test "$(yq '.inputs."image-base".default' "$repo_root/.github/actions/glk/action.yaml")" = "$default_image_base"
test "$(yq '.runs.steps[] | select(.id == "glk-binary") | .env.GLK_IMAGE' "$repo_root/.github/actions/glk/action.yaml")" = '${{ inputs.image-base }}:${{ steps.glk-version.outputs.version }}'

export GITHUB_OUTPUT="$work_dir/output"
export GLK_COMPONENTS_FILE="$components_file"
export GLK_VERSION_INPUT=''
bash "$resolve_script"
test "$(cat "$GITHUB_OUTPUT")" = "version=v1.2.3@${digest}"
resolved_version=$(cat "$GITHUB_OUTPUT")
resolved_version=${resolved_version#version=}

# components-file must only contribute version@digest; image-base controls the repository.
mkdir -p "$work_dir/bin"
cat > "$work_dir/bin/docker" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
case "$1" in
  create) printf '%s\n' "$2" > "$DOCKER_IMAGE_LOG"; echo test-container ;;
  cp) printf '#!/bin/sh\n' > "$3" ;;
  rm) ;;
  *) exit 1 ;;
esac
EOF
chmod +x "$work_dir/bin/docker"
yq '.runs.steps[] | select(.id == "glk-binary") | .run' "$repo_root/.github/actions/glk/action.yaml" > "$work_dir/extract.sh"
PATH="$work_dir/bin:$PATH" DOCKER_IMAGE_LOG="$work_dir/docker-image" RUNNER_TEMP="$work_dir" GLK_IMAGE="${default_image_base}:${resolved_version}" bash "$work_dir/extract.sh"
test "$(cat "$work_dir/docker-image")" = "${default_image_base}:v1.2.3@${digest}"

export GLK_VERSION_INPUT="v2.3.4@${digest}"
export GLK_COMPONENTS_FILE="$work_dir/nonexistent.yaml"
: > "$GITHUB_OUTPUT"
bash "$resolve_script"
test "$(cat "$GITHUB_OUTPUT")" = "version=v2.3.4@${digest}"

for invalid_tag in '' v1.2.3 v1.2.3@sha256:bad; do
  if GLK_VERSION_INPUT="$invalid_tag" bash "$resolve_script" >/dev/null 2>&1; then
    echo "Expected image-tag to be rejected: $invalid_tag" >&2
    exit 1
  fi
done

export GLK_VERSION_INPUT=''
export GLK_COMPONENTS_FILE="$components_file"
yq -i '.components[0].version = "v1.2.4"' "$components_file"
if bash "$resolve_script" >/dev/null 2>&1; then
  echo "Expected a stale component image pin to be rejected" >&2
  exit 1
fi
yq -i 'del(.components[0].resources."gardener-landscape-kit")' "$components_file"
if bash "$resolve_script" >/dev/null 2>&1; then
  echo "Expected a missing component image pin to be rejected" >&2
  exit 1
fi

echo 'GLK image pin tests passed'
