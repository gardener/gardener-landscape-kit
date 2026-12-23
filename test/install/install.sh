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

# Build a clean PATH without yq so we can exercise the awk fallback explicitly.
build_no_yq_bin() {
  local dir="$1"
  mkdir -p "$dir"
  local cmd target
  for cmd in awk basename bash cat chmod cp dirname env grep gunzip gzip ln mkdir mktemp mv openssl rm sed shasum sha256sum tar tr unzip; do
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
while [[ $# -gt 0 ]]; do
  case "$1" in
    -o) dest="$2"; shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
printf '%s\n' "$url" >> "${MOCK_CURL_LOG:?}"
if [[ -n "${MOCK_CURL_FAIL_URL:-}" && "$url" == "$MOCK_CURL_FAIL_URL" ]]; then
  exit 22
fi
key=$(basename "$url")
src="${MOCK_ASSETS_DIR:?}/${key}"
if [[ ! -f "$src" ]]; then
  exit 22
fi
cp "$src" "$dest"
EOF
  chmod +x "$bin_dir/curl"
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

no_yq_bin="$work_dir/no-yq-bin"
build_no_yq_bin "$no_yq_bin"

run_suite() {
  local mode="$1"
  local suite_dir="$work_dir/suite-${mode}"
  local mock_bin="$suite_dir/mock-bin"
  local assets_dir="$suite_dir/assets"
  local curl_log="$suite_dir/curl.log"
  local install_dir="$suite_dir/install"
  local test_path

  mkdir -p "$assets_dir" "$install_dir"
  setup_mocks "$mock_bin"
  if [[ "$mode" == "yq" ]]; then
    test_path="${mock_bin}:${PATH}"
  else
    test_path="${mock_bin}:${no_yq_bin}"
  fi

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

  # 1. Happy path: downloads from official repo, verifies digest, installs digest-keyed binary, ignores stray archive files.
  : > "$curl_log"
  PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" MOCK_ASSETS_DIR="$assets_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc" --install-dir "$install_dir" >/dev/null

  local expected_bin="$install_dir/gardener-landscape-kit-linux-amd64-v1.2.3-${d_linux_amd64#sha256:}"
  test -x "$expected_bin"
  test "$(readlink "$install_dir/glk")" = "$expected_bin"
  test "$("$install_dir/glk")" = "glk-v1.2.3-linux-amd64"
  test ! -e "$install_dir/stray-file"
  test "$(cat "$curl_log")" = "https://github.com/gardener/gardener-landscape-kit/releases/download/v1.2.3/gardener-landscape-kit-linux-amd64.tar.gz"

  # 2. Cache hit: identical version + digest skips download.
  : > "$curl_log"
  PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" MOCK_ASSETS_DIR="$assets_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc" --install-dir "$install_dir" >/dev/null
  test ! -s "$curl_log"

  # 3. Cache invalidation when digest changes for the same version tag.
  make_tarball "$assets_dir/gardener-landscape-kit-linux-amd64.tar.gz" "gardener-landscape-kit-linux-amd64" "glk-v1.2.3-rebuilt"
  local d_linux_rebuilt
  d_linux_rebuilt=$(sha256_file "$assets_dir/gardener-landscape-kit-linux-amd64.tar.gz")
  local desc_rebuilt="$suite_dir/descriptor-rebuilt.yaml"
  write_descriptor "$desc_rebuilt" "github.com/gardener/gardener-landscape-kit" "v1.2.3" "v1.2.3" "$d_linux_rebuilt" "$d_darwin_arm64" "$d_darwin_amd64"

  : > "$curl_log"
  PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" MOCK_ASSETS_DIR="$assets_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_rebuilt" --install-dir "$install_dir" >/dev/null
  test -s "$curl_log"
  test "$("$install_dir/glk")" = "glk-v1.2.3-rebuilt"

  # 4. SHA-256 digest mismatch is rejected before extraction.
  local bad_digest="sha256:$(printf '0%.0s' {1..64})"
  local desc_bad_digest="$suite_dir/descriptor-bad-digest.yaml"
  write_descriptor "$desc_bad_digest" "github.com/gardener/gardener-landscape-kit" "v1.2.3" "v1.2.3" "$bad_digest" "$d_darwin_arm64" "$d_darwin_amd64"
  local mismatch_install="$suite_dir/install-mismatch"
  assert_fails "mismatched archive digest (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" MOCK_ASSETS_DIR="$assets_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_bad_digest" --install-dir "$mismatch_install"
  test ! -e "$mismatch_install/glk"

  # 5. Path traversal version in descriptor is rejected before any download.
  local desc_traversal="$suite_dir/descriptor-traversal.yaml"
  write_descriptor "$desc_traversal" "github.com/gardener/gardener-landscape-kit" "../../../../attacker/evil/releases/download/v1.0.0" "../../../../attacker/evil/releases/download/v1.0.0" "$d_linux_rebuilt"
  : > "$curl_log"
  assert_fails "path traversal version (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" MOCK_ASSETS_DIR="$assets_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_traversal" --install-dir "$suite_dir/install-traversal"
  test ! -s "$curl_log"

  # 6. Double-dot inside version string is rejected.
  local desc_dotdot="$suite_dir/descriptor-dotdot.yaml"
  write_descriptor "$desc_dotdot" "github.com/gardener/gardener-landscape-kit" "v1.2..3" "v1.2..3" "$d_linux_rebuilt"
  assert_fails "double-dot version (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" MOCK_ASSETS_DIR="$assets_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_dotdot" --install-dir "$suite_dir/install-dotdot"

  # 7. Unexpected component.name is rejected.
  local desc_bad_name="$suite_dir/descriptor-bad-name.yaml"
  write_descriptor "$desc_bad_name" "github.com/attacker/gardener-landscape-kit" "v1.2.3" "v1.2.3" "$d_linux_rebuilt"
  assert_fails "unexpected component name (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" MOCK_ASSETS_DIR="$assets_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_bad_name" --install-dir "$suite_dir/install-bad-name"

  # 8. Resource version mismatching component.version is rejected.
  local desc_ver_mismatch="$suite_dir/descriptor-ver-mismatch.yaml"
  write_descriptor "$desc_ver_mismatch" "github.com/gardener/gardener-landscape-kit" "v1.2.3" "v1.2.4" "$d_linux_rebuilt"
  assert_fails "resource vs component version mismatch (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" MOCK_ASSETS_DIR="$assets_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_ver_mismatch" --install-dir "$suite_dir/install-ver-mismatch"

  # 9. --version flag mismatching downloaded descriptor version is rejected.
  cp "$desc_rebuilt" "$assets_dir/component-descriptor.yaml"
  assert_fails "--version mismatch with descriptor (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" MOCK_ASSETS_DIR="$assets_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --version v9.9.9 --install-dir "$suite_dir/install-cli-ver-mismatch"

  # 10. Malformed localReference digest is rejected.
  local desc_malformed_digest="$suite_dir/descriptor-malformed-digest.yaml"
  write_descriptor "$desc_malformed_digest" "github.com/gardener/gardener-landscape-kit" "v1.2.3" "v1.2.3" "sha256:not-a-valid-hex-digest"
  assert_fails "malformed localReference digest (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" MOCK_ASSETS_DIR="$assets_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_malformed_digest" --install-dir "$suite_dir/install-malformed"

  # 11. Duplicate executable resource entries for the same os/arch are rejected.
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
    env PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" MOCK_ASSETS_DIR="$assets_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_dup" --install-dir "$suite_dir/install-dup"

  # 12. Darwin arm64 -> amd64 Rosetta fallback when arm64 is missing from descriptor (verifies amd64 digest).
  local desc_darwin_amd64_only="$suite_dir/descriptor-darwin-amd64-only.yaml"
  write_descriptor "$desc_darwin_amd64_only" "github.com/gardener/gardener-landscape-kit" "v1.2.3" "v1.2.3" "$d_linux_rebuilt" "" "$d_darwin_amd64"
  local install_rosetta1="$suite_dir/install-rosetta1"
  PATH="$test_path" MOCK_UNAME_S="Darwin" MOCK_UNAME_M="arm64" MOCK_ASSETS_DIR="$assets_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_darwin_amd64_only" --install-dir "$install_rosetta1" >/dev/null
  test "$("$install_rosetta1/glk")" = "glk-v1.2.3-darwin-amd64"

  # 13. Darwin arm64 -> amd64 Rosetta fallback on download failure re-resolves and verifies amd64 digest.
  local install_rosetta2="$suite_dir/install-rosetta2"
  PATH="$test_path" MOCK_UNAME_S="Darwin" MOCK_UNAME_M="arm64" MOCK_ASSETS_DIR="$assets_dir" MOCK_CURL_LOG="$curl_log" \
    MOCK_CURL_FAIL_URL="https://github.com/gardener/gardener-landscape-kit/releases/download/v1.2.3/gardener-landscape-kit-darwin-arm64.tar.gz" \
    bash "$repo_root/install.sh" --components-file "$desc_rebuilt" --install-dir "$install_rosetta2" >/dev/null
  test "$("$install_rosetta2/glk")" = "glk-v1.2.3-darwin-amd64"

  # And Rosetta fallback fails if the amd64 digest does not match.
  local desc_rosetta_bad="$suite_dir/descriptor-rosetta-bad.yaml"
  write_descriptor "$desc_rosetta_bad" "github.com/gardener/gardener-landscape-kit" "v1.2.3" "v1.2.3" "$d_linux_rebuilt" "$d_darwin_arm64" "$bad_digest"
  assert_fails "rosetta fallback rejects mismatched amd64 digest (${mode})" \
    env PATH="$test_path" MOCK_UNAME_S="Darwin" MOCK_UNAME_M="arm64" MOCK_ASSETS_DIR="$assets_dir" MOCK_CURL_LOG="$curl_log" \
    MOCK_CURL_FAIL_URL="https://github.com/gardener/gardener-landscape-kit/releases/download/v1.2.3/gardener-landscape-kit-darwin-arm64.tar.gz" \
    bash "$repo_root/install.sh" --components-file "$desc_rosetta_bad" --install-dir "$suite_dir/install-rosetta-bad"

  # 14. Alternative YAML layout (4-space sequence indent, name-first key ordering).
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
  PATH="$test_path" MOCK_UNAME_S="Linux" MOCK_UNAME_M="x86_64" MOCK_ASSETS_DIR="$assets_dir" MOCK_CURL_LOG="$curl_log" \
    bash "$repo_root/install.sh" --components-file "$desc_alt" --install-dir "$install_alt" >/dev/null
  test "$("$install_alt/glk")" = "glk-v1.2.3-rebuilt"
}

run_suite yq
run_suite awk

echo 'GLK install.sh tests passed (yq and awk)'
