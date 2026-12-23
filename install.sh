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
#   /bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/gardener/gardener-landscape-kit/HEAD/install.sh)" -- --version v0.6.0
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
  local file="$1" expected="$2"
  local actual
  actual="$(compute_sha256 "$file")"
  if [[ "$actual" != "$expected" ]]; then
    die "SHA-256 digest mismatch for downloaded archive: expected '${expected}', got '${actual}'."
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

# ── download a component descriptor unless one was provided ──────────────────

[[ -z "$COMPONENTS_FILE" || -z "$COMPONENTS_FILE_DIR" ]] \
  || die "--components-file and --components-file-dir cannot be used together."

if [[ -n "$RELEASE_VERSION" ]]; then
  [[ -z "$COMPONENTS_FILE" ]] \
    || die "--version and --components-file cannot be used together."
  validate_version "$RELEASE_VERSION" \
    || die "Invalid version '${RELEASE_VERSION}'. Expected a release tag such as v0.6.0."
fi

if [[ -z "$COMPONENTS_FILE" ]]; then
  if [[ -n "$RELEASE_VERSION" ]]; then
    DESCRIPTOR_URL="https://github.com/${GITHUB_REPO}/releases/download/${RELEASE_VERSION}/component-descriptor.yaml"
    RELEASE_DESCRIPTION="release ${RELEASE_VERSION}"
  else
    DESCRIPTOR_URL="https://github.com/${GITHUB_REPO}/releases/latest/download/component-descriptor.yaml"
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

  log "Downloading component descriptor for ${RELEASE_DESCRIPTION} ..."
  download "$DESCRIPTOR_URL" "$COMPONENTS_TMP" \
    || die "Could not download component-descriptor.yaml for ${RELEASE_DESCRIPTION}."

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
# descriptor. Prefer yq for robust parsing; fall back to awk when yq is absent.
read_component_metadata() {
  local file="$1"
  local comp_name="" comp_ver=""

  if command -v yq >/dev/null 2>&1; then
    comp_name="$(yq -r '.component.name // ""' "$file")" \
      || die "Failed to parse component descriptor '$file'."
    comp_ver="$(yq -r '.component.version // ""' "$file")" \
      || die "Failed to parse component descriptor '$file'."
  else
    local meta_out
    meta_out="$(awk '
      function ltrim_len(line,    s) { s = line; sub(/[^ ].*/, "", s); return length(s) }
      function clean_val(line,    v) {
        v = line
        sub(/^[^:]*:[[:space:]]*/, "", v)
        sub(/[[:space:]]+#.*$/, "", v)
        sub(/[[:space:]]+$/, "", v)
        if ((v ~ /^".*"$/) || (v ~ /^'\''.*'\''$/)) v = substr(v, 2, length(v) - 2)
        return v
      }
      /^[[:space:]]*($|#)/ { next }
      {
        ind = ltrim_len($0)
        if (ind == 0) {
          in_component = ($0 ~ /^component:[[:space:]]*($|#)/) ? 1 : 0
          next
        }
        if (!in_component) next
        if (ind == 2 && $0 !~ /^  -([[:space:]]|$)/) {
          if ($0 ~ /^  name:[[:space:]]/)    print "name=" clean_val($0)
          if ($0 ~ /^  version:[[:space:]]/) print "version=" clean_val($0)
        }
      }
    ' "$file")"
    local line
    while IFS= read -r line; do
      case "$line" in
        name=*)
          [[ -z "$comp_name" ]] || die "Multiple component.name entries found in '$file'."
          comp_name="${line#name=}"
          ;;
        version=*)
          [[ -z "$comp_ver" ]] || die "Multiple component.version entries found in '$file'."
          comp_ver="${line#version=}"
          ;;
      esac
    done <<< "$meta_out"
  fi

  [[ "$comp_name" == "$COMPONENT_NAME" ]] \
    || die "Unexpected component name '${comp_name}' in '$file' (expected '${COMPONENT_NAME}')."
  validate_version "$comp_ver" \
    || die "Invalid component version '${comp_ver}' in '$file'."

  COMPONENT_VERSION="$comp_ver"
}

resolve_executable_resource() {
  local file="$1" target_os="$2" target_arch="$3"
  local matches=""

  if command -v yq >/dev/null 2>&1; then
    matches="$(yq -r \
      ".component.resources[] | select(.name == \"${BINARY_NAME}\" and .type == \"executable\" and .relation == \"local\" and .extraIdentity.os == \"${target_os}\" and .extraIdentity.architecture == \"${target_arch}\" and (.access.type == \"localBlob/v1\" or .access.type == \"localBlob\")) | (.version // \"\") + \" \" + (.access.localReference // \"\")" \
      "$file")" || die "Failed to parse component descriptor '$file'."
  else
    matches="$(awk \
      -v binary="${BINARY_NAME}" \
      -v target_os="${target_os}" \
      -v target_arch="${target_arch}" '
      function ltrim_len(line,    s) { s = line; sub(/[^ ].*/, "", s); return length(s) }
      function clean_val(line,    v) {
        v = line
        sub(/^[^:]*:[[:space:]]*/, "", v)
        sub(/[[:space:]]+#.*$/, "", v)
        sub(/[[:space:]]+$/, "", v)
        if ((v ~ /^".*"$/) || (v ~ /^'\''.*'\''$/)) v = substr(v, 2, length(v) - 2)
        return v
      }
      function emit_if_match() {
        if (in_item && r_name == binary && r_type == "executable" && r_rel == "local" \
            && r_os == target_os && r_arch == target_arch \
            && (r_access_type == "localBlob/v1" || r_access_type == "localBlob")) {
          print r_ver " " r_local_ref
        }
      }
      function reset_item() {
        r_name=""; r_type=""; r_rel=""; r_ver=""
        r_os=""; r_arch=""; r_access_type=""; r_local_ref=""
        sub_sec=""
      }
      function handle_field(text) {
        sub_sec = ""
        if      (text ~ /^access:[[:space:]]*($|#)/)        sub_sec = "access"
        else if (text ~ /^extraIdentity:[[:space:]]*($|#)/) sub_sec = "extraIdentity"
        else if (text ~ /^name:[[:space:]]/)                r_name = clean_val(text)
        else if (text ~ /^type:[[:space:]]/)                r_type = clean_val(text)
        else if (text ~ /^relation:[[:space:]]/)            r_rel  = clean_val(text)
        else if (text ~ /^version:[[:space:]]/)             r_ver  = clean_val(text)
      }
      BEGIN { in_component=0; in_resources=0; in_item=0; item_indent=-1 }
      /^[[:space:]]*($|#)/ { next }
      {
        ind = ltrim_len($0)
        if (ind == 0) {
          emit_if_match(); reset_item(); in_item = 0
          in_component = ($0 ~ /^component:[[:space:]]*($|#)/) ? 1 : 0
          in_resources = 0; item_indent = -1
          next
        }
        if (!in_component) next
        if (ind == 2 && $0 !~ /^  -([[:space:]]|$)/) {
          emit_if_match(); reset_item(); in_item = 0
          in_resources = ($0 ~ /^  resources:[[:space:]]*($|#)/) ? 1 : 0
          item_indent = -1
          next
        }
        if (!in_resources) next
        if (item_indent == -1 && $0 ~ /^[ ]*-([[:space:]]|$)/) {
          item_indent = ind
        }
        if (ind == item_indent && $0 ~ /^[ ]*-([[:space:]]|$)/) {
          emit_if_match(); reset_item(); in_item = 1
          rest = $0
          sub(/^[ ]*-[[:space:]]*/, "", rest)
          if (rest != "") handle_field(rest)
          next
        }
        if (!in_item) next
        field_indent = item_indent + 2
        sub_indent   = field_indent + 2
        if (ind == field_indent) {
          rest = substr($0, field_indent + 1)
          handle_field(rest)
        } else if (ind == sub_indent) {
          rest = substr($0, sub_indent + 1)
          if (sub_sec == "access") {
            if      (rest ~ /^localReference:[[:space:]]/) r_local_ref   = clean_val(rest)
            else if (rest ~ /^type:[[:space:]]/)           r_access_type = clean_val(rest)
          } else if (sub_sec == "extraIdentity") {
            if      (rest ~ /^os:[[:space:]]/)             r_os   = clean_val(rest)
            else if (rest ~ /^architecture:[[:space:]]/)   r_arch = clean_val(rest)
          }
        }
      }
      END { emit_if_match() }
    ' "$file")"
  fi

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

# ── resolve download URL ──────────────────────────────────────────────────────

if [[ "$OS" == "windows" ]]; then
  ARCHIVE_SUFFIX=".zip"
else
  ARCHIVE_SUFFIX=".tar.gz"
fi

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
    # On darwin/arm64, older releases may only ship amd64 — fall back via Rosetta
    if [[ "$OS" == "darwin" && "$ARCH" == "arm64" ]]; then
      log "arm64 asset not found, falling back to amd64 (runs via Rosetta 2)."
      ARCH="amd64"
      resolve_executable_resource "$COMPONENTS_FILE" "$OS" "$ARCH" \
        || die "Could not find executable resource for '${BINARY_NAME}' (${OS}/${ARCH}) in '$COMPONENTS_FILE'."
      ASSET_NAME="${BINARY_NAME}-${OS}-${ARCH}"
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
    verify_sha256 "$ARCHIVE_TMP" "$EXPECTED_DIGEST"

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
