#!/usr/bin/env bash
#
# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

set -o errexit
set -o nounset
set -o pipefail

# install.sh — downloads and installs a gardener-landscape-kit release.
#
# Usage:
#   /bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/gardener/gardener-landscape-kit/HEAD/install.sh)"
#   /bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/gardener/gardener-landscape-kit/HEAD/install.sh)" -- --version v0.9.2
#   /bin/bash -c "$(curl -fsSL ...)" -- --components-file path/to/component-descriptor.yaml --install-dir ~/.local/bin
#   /bin/bash -c "$(curl -fsSL ...)" -- --components-file-dir ~/.cache/glk
#
# Options:
#   --version VERSION        GLK release to install (default: latest release)
#   --components-file PATH   Path to a release's component-descriptor.yaml
#   --components-file-dir DIR
#                            Directory to save a downloaded component-descriptor.yaml
#   --install-dir DIR        Directory to install the binary into (default: ~/.glk/bin)
#   --no-symlink             Do not create/update a 'glk' symlink in install-dir
#   --help                   Print this help
#
# END_HELP

GITHUB_REPO="gardener/gardener-landscape-kit"
COMPONENT_NAME="github.com/${GITHUB_REPO}"
BINARY_NAME="gardener-landscape-kit"

# Defaults
RELEASE_VERSION=""
COMPONENTS_FILE="${COMPONENTS_FILE:-}"
COMPONENTS_FILE_DIR="${COMPONENTS_FILE_DIR:-}"
INSTALL_DIR="${INSTALL_DIR:-${HOME}/.glk/bin}"
CREATE_SYMLINK=true
RELEASE_JSON_TMP=""
COMPONENTS_TMP=""
ARCHIVE_TMP=""
EXTRACT_TMP=""

# ── helpers ──────────────────────────────────────────────────────────────────

log() { echo "[glk-install] $*"; }
die() { echo "[glk-install] ERROR: $*" >&2; exit 1; }

usage() {
  awk '/^# install\.sh/,/^# END_HELP/' "$0" | grep -v '^# END_HELP' | sed 's/^# \{0,2\}//'
  exit 0
}

cleanup() {
  [[ -z "$RELEASE_JSON_TMP" ]] || rm -f "$RELEASE_JSON_TMP"
  [[ -z "$COMPONENTS_TMP" ]] || rm -f "$COMPONENTS_TMP"
  [[ -z "$ARCHIVE_TMP" ]] || rm -f "$ARCHIVE_TMP"
  [[ -z "$EXTRACT_TMP" ]] || rm -rf "$EXTRACT_TMP"
}

trap cleanup EXIT

validate_version() {
  local ver="$1"
  [[ "$ver" =~ ^v[0-9][0-9A-Za-z.+-]*$ ]] && [[ "$ver" != *".."* ]]
}

validate_sha256_digest() {
  local digest="$1"
  [[ "$digest" =~ ^sha256:[a-f0-9]{64}$ ]]
}

compute_sha256() {
  local file="$1"
  local sum=""
  if command -v sha256sum >/dev/null 2>&1; then
    sum="$(sha256sum "$file" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    sum="$(shasum -a 256 "$file" | awk '{print $1}')"
  elif command -v openssl >/dev/null 2>&1; then
    sum="$(openssl dgst -sha256 "$file" | awk '{print $NF}')"
  else
    die "No SHA-256 tool found (tried sha256sum, shasum, openssl). Install one and retry."
  fi
  sum="$(printf '%s' "$sum" | tr '[:upper:]' '[:lower:]')"
  [[ "$sum" =~ ^[a-f0-9]{64}$ ]] || die "Failed to compute SHA-256 digest for '$file'."
  printf 'sha256:%s\n' "$sum"
}

verify_sha256() {
  local file="$1" expected="$2" label="${3:-downloaded archive}"
  local actual
  actual="$(compute_sha256 "$file")"
  if [[ "$actual" != "$expected" ]]; then
    die "SHA-256 digest mismatch for ${label}: expected '${expected}', got '${actual}'."
  fi
}

download() {
  local url="$1" dest="$2"
  if command -v curl &>/dev/null; then
    curl -fSL --progress-bar -o "$dest" "$url"
  elif command -v wget &>/dev/null; then
    wget -q --show-progress -O "$dest" "$url"
  else
    die "Neither curl nor wget found. Install one and retry."
  fi
}

download_github_api() {
  local url="$1" dest="$2"
  local token="${GH_TOKEN:-${GITHUB_TOKEN:-}}"
  if command -v curl &>/dev/null; then
    if [[ -n "$token" ]]; then
      curl -fsSL \
        -H "Accept: application/vnd.github+json" \
        -H "X-GitHub-Api-Version: 2022-11-28" \
        -H "Authorization: Bearer ${token}" \
        -o "$dest" "$url"
    else
      curl -fsSL \
        -H "Accept: application/vnd.github+json" \
        -H "X-GitHub-Api-Version: 2022-11-28" \
        -o "$dest" "$url"
    fi
  elif command -v wget &>/dev/null; then
    if [[ -n "$token" ]]; then
      wget -q \
        --header="Accept: application/vnd.github+json" \
        --header="X-GitHub-Api-Version: 2022-11-28" \
        --header="Authorization: Bearer ${token}" \
        -O "$dest" "$url"
    else
      wget -q \
        --header="Accept: application/vnd.github+json" \
        --header="X-GitHub-Api-Version: 2022-11-28" \
        -O "$dest" "$url"
    fi
  else
    die "Neither curl nor wget found. Install one and retry."
  fi
}

parse_release_metadata() {
  local json_file="$1"
  local meta=""

  meta="$(jq -r \
    '[(.tag_name // ""), (if .immutable == true then "true" else "false" end), (if .draft == false then "false" else "true" end)] | join(" ")' \
    "$json_file")" || die "Failed to parse GitHub release metadata."

  local line_count=0 first_line="" line
  while IFS= read -r line; do
    [[ -n "$line" ]] || continue
    line_count=$((line_count + 1))
    [[ "$line_count" -eq 1 ]] && first_line="$line"
  done <<< "$meta"
  [[ "$line_count" -eq 1 ]] || die "Malformed GitHub release metadata."

  local tag="" immutable="" draft="" extra=""
  IFS=' ' read -r tag immutable draft extra <<< "$first_line"
  [[ -z "$extra" ]] || die "Malformed GitHub release metadata."

  RELEASE_TAG="$tag"
  RELEASE_IMMUTABLE="$immutable"
  RELEASE_DRAFT="$draft"
}

get_release_asset_digest() {
  local json_file="$1" asset_name="$2"
  local matches=""

  matches="$(jq -r --arg name "$asset_name" \
    '.assets[]? | select(.name == $name) | .digest // ""' \
    "$json_file")" || die "Failed to parse GitHub release assets."

  local match_count=0 digest="" line
  while IFS= read -r line; do
    [[ -n "$line" ]] || continue
    match_count=$((match_count + 1))
    [[ "$match_count" -eq 1 ]] && digest="$line"
  done <<< "$matches"

  if [[ "$match_count" -eq 0 ]]; then
    return 1
  fi
  if [[ "$match_count" -gt 1 ]]; then
    die "Found multiple GitHub release assets named '${asset_name}'."
  fi
  validate_sha256_digest "$digest" \
    || die "Missing or invalid SHA-256 digest '${digest}' for GitHub release asset '${asset_name}'."

  RELEASE_ASSET_DIGEST="$digest"
  return 0
}

fetch_and_verify_immutable_release() {
  local api_url="$1" expected_tag="$2" description="$3"
  RELEASE_JSON_TMP="$(mktemp)"

  log "Verifying GitHub release immutability for ${description} ..."
  download_github_api "$api_url" "$RELEASE_JSON_TMP" \
    || die "Could not fetch GitHub release metadata for ${description}. Set GH_TOKEN/GITHUB_TOKEN if hitting GitHub API rate limits."

  RELEASE_TAG=""
  RELEASE_IMMUTABLE=""
  RELEASE_DRAFT=""
  parse_release_metadata "$RELEASE_JSON_TMP"

  validate_version "$RELEASE_TAG" \
    || die "Invalid release tag '${RELEASE_TAG}' returned by GitHub API."
  if [[ -n "$expected_tag" && "$RELEASE_TAG" != "$expected_tag" ]]; then
    die "GitHub release tag '${RELEASE_TAG}' does not match expected version '${expected_tag}'."
  fi
  if [[ "$RELEASE_DRAFT" != "false" ]]; then
    die "GitHub release '${RELEASE_TAG}' is a draft release. Refusing to install."
  fi
  if [[ "$RELEASE_IMMUTABLE" != "true" ]]; then
    die "GitHub release '${RELEASE_TAG}' is not immutable. Refusing to install from a mutable release."
  fi

  log "Verified immutable GitHub release: ${RELEASE_TAG}"
}

# ── argument parsing ──────────────────────────────────────────────────────────

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version)
      [[ $# -ge 2 ]] || die "--version requires a value."
      RELEASE_VERSION="$2"
      shift 2
      ;;
    --components-file)
      [[ $# -ge 2 ]] || die "--components-file requires a path."
      COMPONENTS_FILE="$2"
      shift 2
      ;;
    --components-file-dir)
      [[ $# -ge 2 && -n "$2" ]] || die "--components-file-dir requires a directory path."
      COMPONENTS_FILE_DIR="$2"
      shift 2
      ;;
    --install-dir)
      [[ $# -ge 2 ]] || die "--install-dir requires a path."
      INSTALL_DIR="$2"
      shift 2
      ;;
    --no-symlink)      CREATE_SYMLINK=false; shift   ;;
    --help|-h)         usage ;;
    *) die "Unknown argument: $1. Run with --help for usage." ;;
  esac
done

# ── check required tools ─────────────────────────────────────────────────────

command -v jq >/dev/null 2>&1 || die "jq is required but was not found. Install jq and retry."
command -v yq >/dev/null 2>&1 || die "yq is required but was not found. Install yq and retry."

# ── download a component descriptor unless one was provided ──────────────────

[[ -z "$COMPONENTS_FILE" || -z "$COMPONENTS_FILE_DIR" ]] \
  || die "--components-file and --components-file-dir cannot be used together."

if [[ -n "$RELEASE_VERSION" ]]; then
  [[ -z "$COMPONENTS_FILE" ]] \
    || die "--version and --components-file cannot be used together."
  validate_version "$RELEASE_VERSION" \
    || die "Invalid version '${RELEASE_VERSION}'. Expected a release tag such as v0.9.2."
fi

if [[ -z "$COMPONENTS_FILE" ]]; then
  if [[ -n "$RELEASE_VERSION" ]]; then
    RELEASE_API_URL="https://api.github.com/repos/${GITHUB_REPO}/releases/tags/${RELEASE_VERSION}"
    RELEASE_DESCRIPTION="release ${RELEASE_VERSION}"
  else
    RELEASE_API_URL="https://api.github.com/repos/${GITHUB_REPO}/releases/latest"
    RELEASE_DESCRIPTION="the latest release"
  fi

  if [[ -n "$COMPONENTS_FILE_DIR" ]]; then
    [[ -d "$COMPONENTS_FILE_DIR" ]] \
      || die "component descriptor directory '$COMPONENTS_FILE_DIR' does not exist."
    COMPONENTS_FILE="${COMPONENTS_FILE_DIR%/}/component-descriptor.yaml"
    [[ ! -d "$COMPONENTS_FILE" ]] \
      || die "component descriptor destination '$COMPONENTS_FILE' is a directory."
    COMPONENTS_TMP="$(mktemp "${COMPONENTS_FILE_DIR%/}/.component-descriptor.yaml.XXXXXX")"
  else
    COMPONENTS_TMP="$(mktemp)"
    COMPONENTS_FILE="$COMPONENTS_TMP"
  fi

  fetch_and_verify_immutable_release "$RELEASE_API_URL" "$RELEASE_VERSION" "$RELEASE_DESCRIPTION"
  RELEASE_VERSION="$RELEASE_TAG"

  RELEASE_ASSET_DIGEST=""
  get_release_asset_digest "$RELEASE_JSON_TMP" "component-descriptor.yaml" \
    || die "Could not find asset 'component-descriptor.yaml' in immutable GitHub release '${RELEASE_TAG}'."
  DESCRIPTOR_DIGEST="$RELEASE_ASSET_DIGEST"

  DESCRIPTOR_URL="https://github.com/${GITHUB_REPO}/releases/download/${RELEASE_TAG}/component-descriptor.yaml"
  log "Downloading component descriptor for release ${RELEASE_TAG} ..."
  download "$DESCRIPTOR_URL" "$COMPONENTS_TMP" \
    || die "Could not download component-descriptor.yaml for release ${RELEASE_TAG}."
  verify_sha256 "$COMPONENTS_TMP" "$DESCRIPTOR_DIGEST" "component-descriptor.yaml"

  if [[ -n "$COMPONENTS_FILE_DIR" ]]; then
    mv -f "$COMPONENTS_TMP" "$COMPONENTS_FILE" \
      || die "Could not save component-descriptor.yaml to '$COMPONENTS_FILE'."
    COMPONENTS_TMP=""
    log "Saved component descriptor to '${COMPONENTS_FILE}'."
  fi
fi

# ── detect OS and architecture ────────────────────────────────────────────────

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$OS" in
  linux)   OS="linux" ;;
  darwin)  OS="darwin" ;;
  mingw*|msys*|cygwin*|windows*) OS="windows" ;;
  *) die "Unsupported OS: $(uname -s)" ;;
esac

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64)    ARCH="amd64" ;;
  aarch64|arm64)   ARCH="arm64" ;;
  *) die "Unsupported architecture: $(uname -m)" ;;
esac

# ── detect version and archive digest from the component descriptor ──────────

[[ -f "$COMPONENTS_FILE" ]] || die "component descriptor not found at '$COMPONENTS_FILE'. Pass --components-file PATH."

# Extract top-level component identity and the platform-specific executable
# resource (version + SHA-256 localReference digest) from the OCM component
# descriptor using yq.
read_component_metadata() {
  local file="$1"
  local comp_name="" comp_ver=""

  comp_name="$(yq -r '.component.name // ""' "$file")" \
    || die "Failed to parse component descriptor '$file'."
  comp_ver="$(yq -r '.component.version // ""' "$file")" \
    || die "Failed to parse component descriptor '$file'."

  [[ "$comp_name" == "$COMPONENT_NAME" ]] \
    || die "Unexpected component name '${comp_name}' in '$file' (expected '${COMPONENT_NAME}')."
  validate_version "$comp_ver" \
    || die "Invalid component version '${comp_ver}' in '$file'."

  COMPONENT_VERSION="$comp_ver"
}

resolve_executable_resource() {
  local file="$1" target_os="$2" target_arch="$3"
  local matches=""

  matches="$(yq -r \
    ".component.resources[] | select(.name == \"${BINARY_NAME}\" and .type == \"executable\" and .relation == \"local\" and .extraIdentity.os == \"${target_os}\" and .extraIdentity.architecture == \"${target_arch}\" and (.access.type == \"localBlob/v1\" or .access.type == \"localBlob\")) | (.version // \"\") + \" \" + (.access.localReference // \"\")" \
    "$file")" || die "Failed to parse component descriptor '$file'."

  local match_count=0 first_match="" line
  while IFS= read -r line; do
    [[ -n "$line" ]] || continue
    match_count=$((match_count + 1))
    if [[ "$match_count" -eq 1 ]]; then
      first_match="$line"
    fi
  done <<< "$matches"

  if [[ "$match_count" -eq 0 ]]; then
    return 1
  fi
  if [[ "$match_count" -gt 1 ]]; then
    die "Found multiple executable resources for '${BINARY_NAME}' (${target_os}/${target_arch}) in '$file'."
  fi

  local res_version="" res_digest="" extra=""
  IFS=' ' read -r res_version res_digest extra <<< "$first_match"
  [[ -z "$extra" ]] \
    || die "Malformed executable resource entry for '${BINARY_NAME}' (${target_os}/${target_arch}) in '$file'."

  validate_version "$res_version" \
    || die "Invalid version '${res_version}' for resource '${BINARY_NAME}' (${target_os}/${target_arch}) in '$file'."
  [[ "$res_version" == "$COMPONENT_VERSION" ]] \
    || die "Executable resource version '${res_version}' does not match component version '${COMPONENT_VERSION}' in '$file'."
  if [[ -n "$RELEASE_VERSION" && "$res_version" != "$RELEASE_VERSION" ]]; then
    die "Component descriptor version '${res_version}' does not match requested --version '${RELEASE_VERSION}'."
  fi
  validate_sha256_digest "$res_digest" \
    || die "Missing or invalid SHA-256 digest '${res_digest}' for resource '${BINARY_NAME}' (${target_os}/${target_arch}) in '$file'."

  VERSION="$res_version"
  EXPECTED_DIGEST="$res_digest"
  return 0
}

COMPONENT_VERSION=""
VERSION=""
EXPECTED_DIGEST=""

read_component_metadata "$COMPONENTS_FILE"

if ! resolve_executable_resource "$COMPONENTS_FILE" "$OS" "$ARCH"; then
  # On darwin/arm64, older releases may only ship amd64 — fall back via Rosetta
  if [[ "$OS" == "darwin" && "$ARCH" == "arm64" ]] && resolve_executable_resource "$COMPONENTS_FILE" "$OS" "amd64"; then
    log "arm64 executable resource not found in descriptor, falling back to amd64 (runs via Rosetta 2)."
    ARCH="amd64"
  else
    die "Could not find executable resource for '${BINARY_NAME}' (${OS}/${ARCH}) in '$COMPONENTS_FILE'."
  fi
fi

ASSET_NAME="${BINARY_NAME}-${OS}-${ARCH}"
log "Found GLK version: ${VERSION} (${EXPECTED_DIGEST})"
log "Platform: ${OS}/${ARCH} → asset '${ASSET_NAME}'"

# ── verify release immutability & cross-check archive digest ─────────────────

if [[ -z "$RELEASE_JSON_TMP" ]]; then
  fetch_and_verify_immutable_release \
    "https://api.github.com/repos/${GITHUB_REPO}/releases/tags/${VERSION}" \
    "$VERSION" \
    "release ${VERSION}"
fi

if [[ "$OS" == "windows" ]]; then
  ARCHIVE_SUFFIX=".zip"
else
  ARCHIVE_SUFFIX=".tar.gz"
fi

verify_release_asset_digest() {
  local asset_filename="$1" expected="$2"
  RELEASE_ASSET_DIGEST=""
  get_release_asset_digest "$RELEASE_JSON_TMP" "$asset_filename" \
    || die "Asset '${asset_filename}' not found in immutable GitHub release '${VERSION}'."
  if [[ "$RELEASE_ASSET_DIGEST" != "$expected" ]]; then
    die "Asset digest mismatch for '${asset_filename}' in release '${VERSION}': component descriptor has '${expected}', GitHub release has '${RELEASE_ASSET_DIGEST}'."
  fi
}

verify_release_asset_digest "${ASSET_NAME}${ARCHIVE_SUFFIX}" "$EXPECTED_DIGEST"

# ── resolve download URL ──────────────────────────────────────────────────────

DOWNLOAD_URL="https://github.com/${GITHUB_REPO}/releases/download/${VERSION}/${ASSET_NAME}${ARCHIVE_SUFFIX}"

# ── prepare install directory and target path ─────────────────────────────────

mkdir -p "$INSTALL_DIR"
VERSIONED_BINARY="${INSTALL_DIR}/${ASSET_NAME}-${VERSION}-${EXPECTED_DIGEST#sha256:}"
SYMLINK_PATH="${INSTALL_DIR}/glk"

# ── extract helper ────────────────────────────────────────────────────────────

extract_asset() {
  local archive="$1" dest_path="$2" binary_name="$3"
  EXTRACT_TMP="$(mktemp -d)"

  if [[ "$OS" == "windows" ]]; then
    unzip -o -j -d "$EXTRACT_TMP" "$archive" "$binary_name"
  else
    tar xzf "$archive" -C "$EXTRACT_TMP" "$binary_name"
  fi

  local extracted="${EXTRACT_TMP}/${binary_name}"
  if [[ -f "$extracted" && ! -L "$extracted" ]]; then
    mv -f "$extracted" "$dest_path"
  else
    die "Expected binary '${binary_name}' not found in archive."
  fi

  rm -rf "$EXTRACT_TMP"
  EXTRACT_TMP=""
}

# ── download and install ──────────────────────────────────────────────────────

# Skip download if the exact versioned, digest-keyed binary already exists
if [[ -f "$VERSIONED_BINARY" ]]; then
  log "Binary already cached at '${VERSIONED_BINARY}', skipping download."
else
  ARCHIVE_TMP="$(mktemp)"

  log "Downloading ${DOWNLOAD_URL} ..."
  if ! download "$DOWNLOAD_URL" "$ARCHIVE_TMP"; then
    # On darwin/arm64, fall back to amd64 via Rosetta if arm64 download fails
    if [[ "$OS" == "darwin" && "$ARCH" == "arm64" ]]; then
      log "arm64 asset not found, falling back to amd64 (runs via Rosetta 2)."
      ARCH="amd64"
      resolve_executable_resource "$COMPONENTS_FILE" "$OS" "$ARCH" \
        || die "Could not find executable resource for '${BINARY_NAME}' (${OS}/${ARCH}) in '$COMPONENTS_FILE'."
      ASSET_NAME="${BINARY_NAME}-${OS}-${ARCH}"
      verify_release_asset_digest "${ASSET_NAME}${ARCHIVE_SUFFIX}" "$EXPECTED_DIGEST"
      DOWNLOAD_URL="https://github.com/${GITHUB_REPO}/releases/download/${VERSION}/${ASSET_NAME}${ARCHIVE_SUFFIX}"
      VERSIONED_BINARY="${INSTALL_DIR}/${ASSET_NAME}-${VERSION}-${EXPECTED_DIGEST#sha256:}"
      if [[ -f "$VERSIONED_BINARY" ]]; then
        log "Binary already cached at '${VERSIONED_BINARY}', skipping download."
      else
        download "$DOWNLOAD_URL" "$ARCHIVE_TMP" \
          || die "Download failed. Check that version '${VERSION}' exists at https://github.com/${GITHUB_REPO}/releases"
      fi
    else
      die "Download failed. Check that version '${VERSION}' exists at https://github.com/${GITHUB_REPO}/releases"
    fi
  fi

  if [[ ! -f "$VERSIONED_BINARY" ]]; then
    log "Verifying SHA-256 digest (${EXPECTED_DIGEST}) ..."
    verify_sha256 "$ARCHIVE_TMP" "$EXPECTED_DIGEST" "downloaded archive"

    if [[ "$OS" == "windows" ]]; then
      INNER_BINARY="${BINARY_NAME}-${OS}-${ARCH}.exe"
    else
      INNER_BINARY="${BINARY_NAME}-${OS}-${ARCH}"
    fi

    extract_asset "$ARCHIVE_TMP" "$VERSIONED_BINARY" "$INNER_BINARY"
    log "Installed to '${VERSIONED_BINARY}'."
  fi
fi

chmod +x "$VERSIONED_BINARY"

# ── create / update symlink ───────────────────────────────────────────────────

if [[ "$CREATE_SYMLINK" == true ]]; then
  ln -sf "$VERSIONED_BINARY" "$SYMLINK_PATH"
  log "Symlink updated: '${SYMLINK_PATH}' → '${VERSIONED_BINARY}'"
fi

# ── print next steps ──────────────────────────────────────────────────────────

echo ""
echo "────────────────────────────────────────────────────────"
echo " gardener-landscape-kit ${VERSION} installed successfully"
echo "────────────────────────────────────────────────────────"
echo ""
echo "Binary:  ${VERSIONED_BINARY}"
if [[ "$CREATE_SYMLINK" == true ]]; then
  echo "Symlink: ${SYMLINK_PATH}"
fi
echo ""

# Check whether INSTALL_DIR is already in PATH
if [[ ":${PATH}:" != *":${INSTALL_DIR}:"* ]]; then
  echo "Add the install directory to your PATH by running:"
  echo ""
  echo "    export PATH=\"${INSTALL_DIR}:\$PATH\""
  echo ""
  echo "To make it permanent, add the line above to your ~/.bashrc or ~/.zshrc."
  echo ""
fi

echo "Next steps:"
echo ""
echo "    glk generate base <TARGET_DIR>"
echo ""
