#!/usr/bin/env bash
#
# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
work_dir=$(mktemp -d)
trap 'rm -rf "$work_dir"' EXIT

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print "sha256:" $1}'
  else
    shasum -a 256 "$1" | awk '{print "sha256:" $1}'
  fi
}

make_tarball() {
  local out_archive="$1" binary_name="$2" payload="$3" extra_file="${4:-}"
  local stage
  stage=$(mktemp -d "$work_dir/stage.XXXXXX")
  printf '#!/usr/bin/env bash\necho "%s"\n' "$payload" > "$stage/$binary_name"
  chmod +x "$stage/$binary_name"
  if [[ -n "$extra_file" ]]; then
    printf 'unexpected\n' > "$stage/$extra_file"
    tar czf "$out_archive" -C "$stage" "$binary_name" "$extra_file"
  else
    tar czf "$out_archive" -C "$stage" "$binary_name"
  fi
  rm -rf "$stage"
}

# Build a clean PATH with only the requested parser tools.
build_tool_bin() {
  local dir="$1"
  shift
  mkdir -p "$dir"
  local cmd target
  for cmd in awk basename bash cat chmod cp dirname env grep gunzip gzip ln mkdir mktemp mv openssl rm sed shasum sha256sum tar tr unzip "$@"; do
    if target=$(command -v "$cmd" 2>/dev/null); then
      ln -sf "$target" "$dir/$cmd"
    fi
  done
}

# Build mock curl + uname in a bin directory.
setup_mocks() {
  local bin_dir="$1"
  mkdir -p "$bin_dir"

  cat > "$bin_dir/uname" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
case "${1:-}" in
  -s) printf '%s\n' "${MOCK_UNAME_S:?}" ;;
  -m) printf '%s\n' "${MOCK_UNAME_M:?}" ;;
  *) exit 1 ;;
esac
EOF
  chmod +x "$bin_dir/uname"

  cat > "$bin_dir/curl" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
dest=""
url=""
headers=()
while [[ $# -gt 0 ]]; do
  case "$1" in
    -o) dest="$2"; shift 2 ;;
    -H) headers+=("$2"); shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
printf '%s\n' "$url" >> "${MOCK_CURL_LOG:?}"
if [[ -n "${MOCK_CURL_HEADERS_LOG:-}" && ${#headers[@]} -gt 0 ]]; then
  printf '%s\n' "${headers[@]}" >> "$MOCK_CURL_HEADERS_LOG"
fi
if [[ -n "${MOCK_CURL_FAIL_URL:-}" && "$url" == "$MOCK_CURL_FAIL_URL" ]]; then
  exit 22
fi
case "$url" in
  https://api.github.com/repos/*/releases/latest)
    src="${MOCK_RELEASE_JSON_OVERRIDE:-${MOCK_API_DIR:?}/latest.json}"
    ;;
  https://api.github.com/repos/*/releases/tags/*)
    tag="${url##*/}"
    src="${MOCK_RELEASE_JSON_OVERRIDE:-${MOCK_API_DIR:?}/tag-${tag}.json}"
    ;;
  *)
    key=$(basename "$url")
    src="${MOCK_ASSETS_DIR:?}/${key}"
    ;;
esac
if [[ ! -f "$src" ]]; then
  exit 22
fi
cp "$src" "$dest"
EOF
  chmod +x "$bin_dir/curl"
}

write_release_json() {
  local path="$1" tag="$2" immutable="$3" draft="$4" desc_digest="$5" linux_amd64_digest="$6" darwin_arm64_digest="${7:-}" darwin_amd64_digest="${8:-}"
  cat > "$path" <<EOF
{
  "tag_name": "${tag}",
  "immutable": ${immutable},
  "draft": ${draft},
  "assets": [
    {
      "name": "component-descriptor.yaml",
      "digest": "${desc_digest}"
    },
    {
      "name": "gardener-landscape-kit-linux-amd64.tar.gz",
      "digest": "${linux_amd64_digest}"
    }
EOF
  if [[ -n "$darwin_arm64_digest" ]]; then
    cat >> "$path" <<EOF
    ,
    {
      "name": "gardener-landscape-kit-darwin-arm64.tar.gz",
      "digest": "${darwin_arm64_digest}"
    }
EOF
  fi
  if [[ -n "$darwin_amd64_digest" ]]; then
    cat >> "$path" <<EOF
    ,
    {
      "name": "gardener-landscape-kit-darwin-amd64.tar.gz",
      "digest": "${darwin_amd64_digest}"
    }
EOF
  fi
  cat >> "$path" <<'EOF'
  ]
}
EOF
}

write_descriptor() {
  local path="$1" comp_name="$2" comp_ver="$3" res_ver="$4" linux_amd64_digest="$5" darwin_arm64_digest="${6:-}" darwin_amd64_digest="${7:-}"
  cat > "$path" <<EOF
component:
  componentReferences: []
  name: ${comp_name}
  resources:
  - access:
      imageReference: ghcr.io/fluxcd/flux-cli:v2.10.0
      type: ociRegistry
    labels:
    - name: imagevector.gardener.cloud/name
      value: flux-cli
    name: flux-cli
    relation: external
    type: ociImage
    version: v2.10.0
  - access:
      globalAccess: null
      localReference: ${linux_amd64_digest}
      mediaType: application/data
      type: localBlob/v1
    extraIdentity:
      architecture: amd64
      os: linux
    labels:
    - name: gardener.cloud/purposes
      value:
      - executable
    name: gardener-landscape-kit
    relation: local
    type: executable
    version: ${res_ver}
EOF
  if [[ -n "$darwin_arm64_digest" ]]; then
    cat >> "$path" <<EOF
  - access:
      globalAccess: null
      localReference: ${darwin_arm64_digest}
      mediaType: application/data
      type: localBlob/v1
    extraIdentity:
      architecture: arm64
      os: darwin
    labels: []
    name: gardener-landscape-kit
    relation: local
    type: executable
    version: ${res_ver}
EOF
  fi
  if [[ -n "$darwin_amd64_digest" ]]; then
    cat >> "$path" <<EOF
  - access:
      globalAccess: null
      localReference: ${darwin_amd64_digest}
      mediaType: application/data
      type: localBlob/v1
    extraIdentity:
      architecture: amd64
      os: darwin
    labels: []
    name: gardener-landscape-kit
    relation: local
    type: executable
    version: ${res_ver}
EOF
  fi
  cat >> "$path" <<EOF
  sources:
  - name: main-source
    type: git
    version: ${comp_ver}
  version: ${comp_ver}
meta:
  schemaVersion: v2
EOF
}

assert_fails() {
  local label="$1"
  shift
  if "$@" >/dev/null 2>&1; then
    echo "FAIL: expected failure for: ${label}" >&2
    exit 1
  fi
}

run_suite() {
  local mode="$1"
  shift
  local suite_dir="$work_dir/suite-${mode}"
  local mock_bin="$suite_dir/mock-bin"
  local tool_bin="$suite_dir/tool-bin"
  local assets_dir="$suite_dir/assets"
  local api_dir="$suite_dir/api"
  local curl_log="$suite_dir/curl.log"
  local headers_log="$suite_dir/headers.log"
  local install_dir="$suite_dir/install"
  local test_path

  mkdir -p "$assets_dir" "$api_dir" "$install_dir"
  setup_mocks "$mock_bin"
  build_tool_bin "$tool_bin" "$@"
  test_path="${mock_bin}:${tool_bin}"

  # Create valid archives (including a stray file in linux-amd64 to verify isolated single-file extraction).
  make_tarball "$assets_dir/gardener-landscape-kit-linux-amd64.tar.gz" "gardener-landscape-kit-linux-amd64" "glk-v1.2.3-linux-amd64" "stray-file"
  make_tarball "$assets_dir/gardener-landscape-kit-darwin-arm64.tar.gz" "gardener-landscape-kit-darwin-arm64" "glk-v1.2.3-darwin-arm64"
  make_tarball "$assets_dir/gardener-landscape-kit-darwin-amd64.tar.gz" "gardener-landscape-kit-darwin-amd64" "glk-v1.2.3-darwin-amd64"

  local d_linux_amd64 d_darwin_arm64 d_darwin_amd64
  d_linux_amd64=$(sha256_file "$assets_dir/gardener-landscape-kit-linux-amd64.tar.gz")
  d_darwin_arm64=$(sha256_file "$assets_dir/gardener-landscape-kit-darwin-arm64.tar.gz")
  d_darwin_amd64=$(sha256_file "$assets_dir/gardener-landscape-kit-darwin-amd64.tar.gz")

  local desc="$suite_dir/component-descriptor.yaml"
  write_descriptor "$desc" "github.com/gardener/gardener-landscape-kit" "v1.2.3" "v1.2.3" "$d_linux_amd64" "$d_darwin_arm64" "$d_darwin_amd64"
  cp "$desc" "$assets_dir/component-descriptor.yaml"
  local d_desc
  d_desc=$(sha256_file "$desc")

  write_release_json "$api_dir/tag-v1.2.3.json" "v1.2.3" true false "$d_desc" "$d_linux_amd64" "$d_darwin_arm64" "$d_darwin_amd64"
  cp "$api_dir/tag-v1.2.3.json" "$api_dir/latest.json"

  # 1. Happy path (--components-file): verifies immutable release, downloads from official repo,
  # verifies digest, installs digest-keyed binary, ignores stray archive files, forwards GH_TOKEN.
  : > "$curl_log"
  : > "$headers_log"
  PATH="$test_path" GH_TOKEN="test-token-123" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" MOCK_CURL_HEADERS_LOG="$headers_log" \
    bash "$repo_root/install.sh" --components-file "$desc" --install-dir "$install_dir" >/dev/null

  local expected_bin="$install_dir/gardener-landscape-kit-linux-amd64-v1.2.3-${d_linux_amd64#sha256:}"
  test -x "$expected_bin"
  test "$(readlink "$install_dir/glk")" = "$expected_bin"
  test "$("$install_dir/glk")" = "glk-v1.2.3-linux-amd64"
  test ! -e "$install_dir/stray-file"
  grep -qx "https://api.github.com/repos/gardener/gardener-landscape-kit/releases/tags/v1.2.3" "$curl_log"
  grep -qx "https://github.com/gardener/gardener-landscape-kit/releases/download/v1.2.3/gardener-landscape-kit-linux-amd64.tar.gz" "$curl_log"
  grep -qx "Authorization: Bearer test-token-123" "$headers_log"

  # 2. Happy path (latest + --components-file-dir): verifies immutability and descriptor digest before saving.
  local desc_dir="$suite_dir/saved-desc"
  local install_latest="$suite_dir/install-latest"
  mkdir -p "$desc_dir"
  : > "$curl_log"
  PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file-dir "$desc_dir" --install-dir "$install_latest" >/dev/null
  test -f "$desc_dir/component-descriptor.yaml"
  test "$("$install_latest/glk")" = "glk-v1.2.3-linux-amd64"
  grep -qx "https://api.github.com/repos/gardener/gardener-landscape-kit/releases/latest" "$curl_log"

  # 3. Cache hit: identical version + digest skips archive download (still verifies release immutability).
  : > "$curl_log"
  PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc" --install-dir "$install_dir" >/dev/null
  test "$(cat "$curl_log")" = "https://api.github.com/repos/gardener/gardener-landscape-kit/releases/tags/v1.2.3"

  # 4. Cache invalidation when digest changes for the same version tag.
  make_tarball "$assets_dir/gardener-landscape-kit-linux-amd64.tar.gz" "gardener-landscape-kit-linux-amd64" "glk-v1.2.3-rebuilt"
  local d_linux_rebuilt
  d_linux_rebuilt=$(sha256_file "$assets_dir/gardener-landscape-kit-linux-amd64.tar.gz")
  local desc_rebuilt="$suite_dir/descriptor-rebuilt.yaml"
  write_descriptor "$desc_rebuilt" "github.com/gardener/gardener-landscape-kit" "v1.2.3" "v1.2.3" "$d_linux_rebuilt" "$d_darwin_arm64" "$d_darwin_amd64"
  cp "$desc_rebuilt" "$assets_dir/component-descriptor.yaml"
  d_desc=$(sha256_file "$desc_rebuilt")
  write_release_json "$api_dir/tag-v1.2.3.json" "v1.2.3" true false "$d_desc" "$d_linux_rebuilt" "$d_darwin_arm64" "$d_darwin_amd64"
  cp "$api_dir/tag-v1.2.3.json" "$api_dir/latest.json"

  : > "$curl_log"
  PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_rebuilt" --install-dir "$install_dir" >/dev/null
  grep -qx "https://github.com/gardener/gardener-landscape-kit/releases/download/v1.2.3/gardener-landscape-kit-linux-amd64.tar.gz" "$curl_log"
  test "$("$install_dir/glk")" = "glk-v1.2.3-rebuilt"

  # 5. Mutable GitHub release (immutable: false) is rejected via --components-file and --version,
  # and never writes into --components-file-dir.
  local mutable_json="$suite_dir/release-mutable.json"
  write_release_json "$mutable_json" "v1.2.3" false false "$d_desc" "$d_linux_rebuilt" "$d_darwin_arm64" "$d_darwin_amd64"
  local mutable_desc_dir="$suite_dir/mutable-desc-dir"
  mkdir -p "$mutable_desc_dir"
  : > "$curl_log"
  assert_fails "mutable release rejected via --components-file (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_RELEASE_JSON_OVERRIDE="$mutable_json" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_rebuilt" --install-dir "$suite_dir/install-mutable-1"
  test "$(cat "$curl_log")" = "https://api.github.com/repos/gardener/gardener-landscape-kit/releases/tags/v1.2.3"

  assert_fails "mutable release rejected via --version (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_RELEASE_JSON_OVERRIDE="$mutable_json" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --version v1.2.3 --components-file-dir "$mutable_desc_dir" --install-dir "$suite_dir/install-mutable-2"
  test ! -e "$mutable_desc_dir/component-descriptor.yaml"

  # 6. Draft release and string "true" for immutable are rejected (fail-closed).
  local draft_json="$suite_dir/release-draft.json"
  write_release_json "$draft_json" "v1.2.3" true true "$d_desc" "$d_linux_rebuilt"
  assert_fails "draft release rejected (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_RELEASE_JSON_OVERRIDE="$draft_json" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_rebuilt" --install-dir "$suite_dir/install-draft"

  local string_bool_json="$suite_dir/release-string-bool.json"
  write_release_json "$string_bool_json" "v1.2.3" '"true"' false "$d_desc" "$d_linux_rebuilt"
  assert_fails "non-boolean immutable rejected (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_RELEASE_JSON_OVERRIDE="$string_bool_json" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_rebuilt" --install-dir "$suite_dir/install-strbool"

  # 7. Descriptor digest mismatch against GitHub release asset digest is rejected before archive download.
  local bad_digest="sha256:$(printf '0%.0s' {1..64})"
  local desc_bad_digest="$suite_dir/descriptor-bad-digest.yaml"
  write_descriptor "$desc_bad_digest" "github.com/gardener/gardener-landscape-kit" "v1.2.3" "v1.2.3" "$bad_digest" "$d_darwin_arm64" "$d_darwin_amd64"
  : > "$curl_log"
  assert_fails "descriptor vs release API digest mismatch (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_bad_digest" --install-dir "$suite_dir/install-api-mismatch"
  test "$(cat "$curl_log")" = "https://api.github.com/repos/gardener/gardener-landscape-kit/releases/tags/v1.2.3"

  # 8. Downloaded archive SHA-256 mismatch (CDN/transport tampering) is rejected before extraction.
  local tampered_json="$suite_dir/release-tampered-download.json"
  write_release_json "$tampered_json" "v1.2.3" true false "$d_desc" "$bad_digest" "$d_darwin_arm64" "$d_darwin_amd64"
  local mismatch_install="$suite_dir/install-mismatch"
  assert_fails "downloaded archive SHA-256 mismatch (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_RELEASE_JSON_OVERRIDE="$tampered_json" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_bad_digest" --install-dir "$mismatch_install"
  test ! -e "$mismatch_install/glk"

  # 9. Downloaded component-descriptor.yaml digest mismatch is rejected and not saved.
  local bad_desc_json="$suite_dir/release-bad-desc-digest.json"
  write_release_json "$bad_desc_json" "v1.2.3" true false "$bad_digest" "$d_linux_rebuilt"
  local bad_desc_dir="$suite_dir/bad-desc-dir"
  mkdir -p "$bad_desc_dir"
  assert_fails "downloaded descriptor SHA-256 mismatch (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_RELEASE_JSON_OVERRIDE="$bad_desc_json" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --version v1.2.3 --components-file-dir "$bad_desc_dir" --install-dir "$suite_dir/install-bad-desc"
  test ! -e "$bad_desc_dir/component-descriptor.yaml"

  # 10. Path traversal version in descriptor is rejected before any network call.
  local desc_traversal="$suite_dir/descriptor-traversal.yaml"
  write_descriptor "$desc_traversal" "github.com/gardener/gardener-landscape-kit" "../../../../attacker/evil/releases/download/v1.0.0" "../../../../attacker/evil/releases/download/v1.0.0" "$d_linux_rebuilt"
  : > "$curl_log"
  assert_fails "path traversal version (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_traversal" --install-dir "$suite_dir/install-traversal"
  test ! -s "$curl_log"

  # 11. Double-dot inside version string is rejected.
  local desc_dotdot="$suite_dir/descriptor-dotdot.yaml"
  write_descriptor "$desc_dotdot" "github.com/gardener/gardener-landscape-kit" "v1.2..3" "v1.2..3" "$d_linux_rebuilt"
  assert_fails "double-dot version (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_dotdot" --install-dir "$suite_dir/install-dotdot"

  # 12. Unexpected component.name is rejected.
  local desc_bad_name="$suite_dir/descriptor-bad-name.yaml"
  write_descriptor "$desc_bad_name" "github.com/attacker/gardener-landscape-kit" "v1.2.3" "v1.2.3" "$d_linux_rebuilt"
  assert_fails "unexpected component name (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_bad_name" --install-dir "$suite_dir/install-bad-name"

  # 13. Resource version mismatching component.version is rejected.
  local desc_ver_mismatch="$suite_dir/descriptor-ver-mismatch.yaml"
  write_descriptor "$desc_ver_mismatch" "github.com/gardener/gardener-landscape-kit" "v1.2.3" "v1.2.4" "$d_linux_rebuilt"
  assert_fails "resource vs component version mismatch (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_ver_mismatch" --install-dir "$suite_dir/install-ver-mismatch"

  # 14. --version flag mismatching release API tag_name or downloaded descriptor version is rejected.
  write_release_json "$api_dir/tag-v9.9.9.json" "v9.9.9" true false "$d_desc" "$d_linux_rebuilt"
  assert_fails "--version mismatch with descriptor (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --version v9.9.9 --install-dir "$suite_dir/install-cli-ver-mismatch"

  # 15. Malformed localReference digest is rejected.
  local desc_malformed_digest="$suite_dir/descriptor-malformed-digest.yaml"
  write_descriptor "$desc_malformed_digest" "github.com/gardener/gardener-landscape-kit" "v1.2.3" "v1.2.3" "sha256:not-a-valid-hex-digest"
  assert_fails "malformed localReference digest (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_malformed_digest" --install-dir "$suite_dir/install-malformed"

  # 16. Duplicate executable resource entries for the same os/arch are rejected.
  local desc_dup="$suite_dir/descriptor-dup.yaml"
  cat > "$desc_dup" <<EOF
component:
  name: github.com/gardener/gardener-landscape-kit
  version: v1.2.3
  resources:
  - access:
      localReference: ${d_linux_rebuilt}
      type: localBlob/v1
    extraIdentity:
      architecture: amd64
      os: linux
    name: gardener-landscape-kit
    relation: local
    type: executable
    version: v1.2.3
  - access:
      localReference: ${d_linux_rebuilt}
      type: localBlob/v1
    extraIdentity:
      architecture: amd64
      os: linux
    name: gardener-landscape-kit
    relation: local
    type: executable
    version: v1.2.3
EOF
  assert_fails "duplicate executable resources (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_dup" --install-dir "$suite_dir/install-dup"

  # 17. Darwin arm64 -> amd64 Rosetta fallback when arm64 is missing from descriptor (verifies amd64 digest).
  local desc_darwin_amd64_only="$suite_dir/descriptor-darwin-amd64-only.yaml"
  write_descriptor "$desc_darwin_amd64_only" "github.com/gardener/gardener-landscape-kit" "v1.2.3" "v1.2.3" "$d_linux_rebuilt" "" "$d_darwin_amd64"
  local install_rosetta1="$suite_dir/install-rosetta1"
  PATH="$test_path" MOCK_UNAME_S="Darwin" MOCK_UNAME_M="arm64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_darwin_amd64_only" --install-dir "$install_rosetta1" >/dev/null
  test "$("$install_rosetta1/glk")" = "glk-v1.2.3-darwin-amd64"

  # 18. Darwin arm64 -> amd64 Rosetta fallback on download failure re-resolves and verifies amd64 digest.
  local install_rosetta2="$suite_dir/install-rosetta2"
  PATH="$test_path" MOCK_UNAME_S="Darwin" MOCK_UNAME_M="arm64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    MOCK_CURL_FAIL_URL="https://github.com/gardener/gardener-landscape-kit/releases/download/v1.2.3/gardener-landscape-kit-darwin-arm64.tar.gz" \
    bash "$repo_root/install.sh" --components-file "$desc_rebuilt" --install-dir "$install_rosetta2" >/dev/null
  test "$("$install_rosetta2/glk")" = "glk-v1.2.3-darwin-amd64"

  # And Rosetta fallback fails if the amd64 digest does not match.
  local desc_rosetta_bad="$suite_dir/descriptor-rosetta-bad.yaml"
  write_descriptor "$desc_rosetta_bad" "github.com/gardener/gardener-landscape-kit" "v1.2.3" "v1.2.3" "$d_linux_rebuilt" "$d_darwin_arm64" "$bad_digest"
  assert_fails "rosetta fallback rejects mismatched amd64 digest (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Darwin" MOCK_UNAME_M="arm64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    MOCK_CURL_FAIL_URL="https://github.com/gardener/gardener-landscape-kit/releases/download/v1.2.3/gardener-landscape-kit-darwin-arm64.tar.gz" \
    bash "$repo_root/install.sh" --components-file "$desc_rosetta_bad" --install-dir "$suite_dir/install-rosetta-bad"

  # 19. Alternative YAML layout (4-space sequence indent, name-first key ordering).
  local desc_alt="$suite_dir/descriptor-alt.yaml"
  cat > "$desc_alt" <<EOF
component:
  name: "github.com/gardener/gardener-landscape-kit"
  version: 'v1.2.3'
  resources:
    - name: gardener-landscape-kit
      type: executable
      relation: local
      version: "v1.2.3"
      extraIdentity:
        os: linux
        architecture: amd64
      access:
        type: localBlob
        localReference: '${d_linux_rebuilt}'
EOF
  local install_alt="$suite_dir/install-alt"
  PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_alt" --install-dir "$install_alt" >/dev/null
  test "$("$install_alt/glk")" = "glk-v1.2.3-rebuilt"
  # 20. Missing jq or yq fails fast before any network call (while --help still succeeds).
  local no_jq_bin="$suite_dir/no-jq-bin"
  local no_yq_bin="$suite_dir/no-yq-bin"
  build_tool_bin "$no_jq_bin" yq
  build_tool_bin "$no_yq_bin" jq

  : > "$curl_log"
  assert_fails "missing jq fails fast" \
    env PATH="${mock_bin}:${no_jq_bin}" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_rebuilt" --install-dir "$suite_dir/install-no-jq"
  test ! -s "$curl_log"

  assert_fails "missing yq fails fast" \
    env PATH="${mock_bin}:${no_yq_bin}" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" \
    MOCK_ASSETS_DIR="$assets_dir" MOCK_API_DIR="$api_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_rebuilt" --install-dir "$suite_dir/install-no-yq"
  test ! -s "$curl_log"

  PATH="${mock_bin}:${no_jq_bin}" bash "$repo_root/install.sh" --help >/dev/null
}

run_suite "jq+yq" jq yq

echo 'GLK install.sh tests passed'
