#!/usr/bin/env bash
# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

set -o errexit
set -o pipefail

COMMAND="${1:-up}"
VALID_COMMANDS=("up" "down" "cleanup-registry-ca" "ensure-registry-tls" "write-registry-ca-secrets")

INFRA_COMPOSE_FILE="$(dirname "$0")/infra/docker-compose.yaml"
DIR_REGISTRY_TLS="$(dirname "$0")/infra/registry/tls"
REGISTRY_HOST="glk-registry.local.gardener.cloud"
REGISTRY_CA_CN="GLK Local Registry CA"
REGISTRY_CA_FILE_BASE="glk-local-registry-ca"
CA_TRUST_ANCHOR_DIRS=("/etc/pki/ca-trust/source/anchors" "/etc/ca-certificates/trust-source/anchors")

SUDO=""
if [[ "$(id -u)" != "0" ]]; then
  SUDO="sudo "
fi

ca_trust_anchor_dir() {
  local dir
  for dir in "${CA_TRUST_ANCHOR_DIRS[@]}"; do
    if [[ -d "$dir" ]]; then
      echo "$dir"
      return 0
    fi
  done
  return 1
}

cleanup_registry_ca() {
  if [[ "$(uname -s)" == "Darwin" ]]; then
    echo "> Removing registry CA from macOS login keychain..."
    security delete-certificate -c "$REGISTRY_CA_CN" ~/Library/Keychains/login.keychain-db 2>/dev/null || true
  elif [[ "$(uname -s)" == "Linux" ]]; then
    local anchor_dir
    if command -v update-ca-certificates >/dev/null 2>&1; then
      echo "> Removing registry CA from /usr/local/share/ca-certificates/..."
      ${SUDO}rm -f /usr/local/share/ca-certificates/${REGISTRY_CA_FILE_BASE}.crt
      ${SUDO}update-ca-certificates --fresh >/dev/null 2>&1 || true
    elif command -v update-ca-trust >/dev/null 2>&1 && anchor_dir="$(ca_trust_anchor_dir)"; then
      echo "> Removing registry CA from ${anchor_dir}/..."
      ${SUDO}rm -f "${anchor_dir}/${REGISTRY_CA_FILE_BASE}.pem"
      ${SUDO}update-ca-trust extract >/dev/null 2>&1 || true
    fi
  fi
}

# The local registry is served over HTTPS with a self-signed CA (generated once and reused across restarts).
# The Go-based tools that push to it (skaffold, helm) verify the server certificate, so the CA must be
# installed into the OS trust store.
ensure_registry_tls() {
  local ca_crt="$DIR_REGISTRY_TLS/ca.crt"
  local ca_key="$DIR_REGISTRY_TLS/ca.key"
  local tls_crt="$DIR_REGISTRY_TLS/registry.crt"
  local tls_key="$DIR_REGISTRY_TLS/registry.key"

  mkdir -p "$DIR_REGISTRY_TLS"

  # Regenerate if any certificate is expired or expiring within 30 days (certs are valid for 180 days).
  for cert_file in "$ca_crt" "$tls_crt"; do
    if [[ -f "$cert_file" ]] && ! openssl x509 -in "$cert_file" -noout -checkend 2592000 2>/dev/null; then
      echo "> Registry certificate $cert_file is expired or expiring soon, regenerating..."
      rm -f "$ca_crt" "$ca_key" "$tls_crt" "$tls_key"
      cleanup_registry_ca
      break
    fi
  done

  if [[ ! -f "$ca_crt" || ! -f "$tls_crt" || ! -f "$tls_key" ]]; then
    echo "> Generating self-signed CA and server certificate for $REGISTRY_HOST..."
    local cnf
    cnf="$(mktemp)"
    cat > "$cnf" <<EOF
[req]
distinguished_name = dn
[dn]
[v3_ca]
basicConstraints = critical,CA:TRUE
subjectKeyIdentifier = hash
keyUsage = critical,keyCertSign,cRLSign
nameConstraints = critical,permitted;DNS:$REGISTRY_HOST,permitted;DNS:localhost,permitted;IP:127.0.0.1/255.255.255.255,permitted;IP:::1/ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff
[v3_server]
basicConstraints = CA:FALSE
subjectKeyIdentifier = hash
authorityKeyIdentifier = keyid:always,issuer
keyUsage = critical,digitalSignature,keyEncipherment
extendedKeyUsage = serverAuth
subjectAltName = @alt_names
[alt_names]
DNS.1 = $REGISTRY_HOST
DNS.2 = localhost
IP.1 = 127.0.0.1
IP.2 = ::1
EOF

    openssl req -x509 -newkey rsa:4096 -sha256 -days 180 -nodes \
      -set_serial 1 \
      -keyout "$ca_key" -out "$ca_crt" \
      -subj "/CN=$REGISTRY_CA_CN" \
      -config "$cnf" -extensions v3_ca 2>/dev/null

    local csr
    csr="$(mktemp)"
    openssl req -newkey rsa:4096 -sha256 -nodes \
      -keyout "$tls_key" -out "$csr" \
      -subj "/CN=$REGISTRY_HOST" -config "$cnf" 2>/dev/null
    openssl x509 -req -in "$csr" -CA "$ca_crt" -CAkey "$ca_key" \
      -set_serial 1 \
      -out "$tls_crt" -days 180 -sha256 \
      -extfile "$cnf" -extensions v3_server 2>/dev/null

    rm -f "$cnf" "$csr"

    # Restart the registry container if it is already running so it picks up the new cert immediately.
    docker compose -f "$INFRA_COMPOSE_FILE" restart glk-registry 2>/dev/null || true
  else
    echo "> Reusing existing registry TLS certificates in $DIR_REGISTRY_TLS."
  fi

  # Add the CA to the OS trust store so Go tools (skaffold, helm) trust the registry.
  if [[ "$(uname -s)" == "Darwin" ]]; then
    if ! security find-certificate -c "$REGISTRY_CA_CN" ~/Library/Keychains/login.keychain-db >/dev/null 2>&1; then
      echo "> Adding registry CA to macOS login keychain (run 'make cleanup-local-registry-ca' to undo); you may be prompted for your login password..."
      security add-trusted-cert -d -r trustRoot \
        -k ~/Library/Keychains/login.keychain-db "$ca_crt"
    fi
  elif [[ "$(uname -s)" == "Linux" ]]; then
    if [[ -n "$SUDO" ]]; then
      echo "> Installing the registry CA into the system trust store may prompt for your sudo password... (run 'make cleanup-local-registry-ca' to undo)"
    fi
    local anchor_dir
    if command -v update-ca-certificates >/dev/null 2>&1; then
      local trust_anchor="/usr/local/share/ca-certificates/${REGISTRY_CA_FILE_BASE}.crt"
      if ! cmp -s "$ca_crt" "$trust_anchor" 2>/dev/null; then
        echo "> Installing registry CA into $trust_anchor..."
        ${SUDO}cp "$ca_crt" "$trust_anchor"
        ${SUDO}update-ca-certificates >/dev/null
      fi
    elif command -v update-ca-trust >/dev/null 2>&1 && anchor_dir="$(ca_trust_anchor_dir)"; then
      # RHEL/Fedora, Arch Linux
      local trust_anchor="${anchor_dir}/${REGISTRY_CA_FILE_BASE}.pem"
      if ! cmp -s "$ca_crt" "$trust_anchor" 2>/dev/null; then
        echo "> Installing registry CA into $trust_anchor..."
        ${SUDO}cp "$ca_crt" "$trust_anchor"
        ${SUDO}update-ca-trust extract >/dev/null
      fi
    elif command -v update-ca-trust >/dev/null 2>&1; then
      echo "> WARNING: update-ca-trust found, but none of its trust anchor directories exist (${CA_TRUST_ANCHOR_DIRS[*]}); skaffold/helm may not trust the registry. Copy $ca_crt into your distribution's trust anchor directory and run 'update-ca-trust extract'." >&2
    else
      echo "> WARNING: no supported CA trust tool found; skaffold/helm may not trust the registry. Install the 'ca-certificates' package and run 'make kind-up' again, or add $ca_crt to your system trust store manually." >&2
    fi
  fi
  # Install the CA into any running kind nodes so containerd can pull from the HTTPS registry.
  # kind nodes are Debian-based, so /usr/local/share/ca-certificates + update-ca-certificates is the right path.
  for node in $(docker ps --filter "label=io.x-k8s.kind.cluster" --format "{{.Names}}" 2>/dev/null); do
    if ! docker exec "$node" grep -q "$REGISTRY_CA_CN" /usr/local/share/ca-certificates/${REGISTRY_CA_FILE_BASE}.crt 2>/dev/null; then
      echo "> Installing registry CA into kind node $node..."
      docker cp "$ca_crt" "$node:/usr/local/share/ca-certificates/${REGISTRY_CA_FILE_BASE}.crt"
      docker exec "$node" update-ca-certificates >/dev/null
      docker exec "$node" systemctl restart containerd 2>/dev/null || true
    fi
  done
}

# Write the registry CA as a Kubernetes Secret manifest to the gardener dev-setup directories that reference it.
# The upstream kustomization.yaml for provider-local/extension lists secret-registry-ca.yaml as a resource;
# without this file kustomize fails during e2e-prepare.
write_registry_ca_secrets() {
  local ca_crt="$DIR_REGISTRY_TLS/ca.crt"
  [[ -f "$ca_crt" ]] || return 0

  local gardener_dev_dir
  gardener_dev_dir="$(dirname "$0")/../dev/gardener/dev-setup"
  [[ -d "$gardener_dev_dir" ]] || return 0

  local dest
  for dest in \
    "$gardener_dev_dir/extensions/provider-local/components/extension/secret-registry-ca.yaml" \
    "$gardener_dev_dir/gardenlet/base/secret-registry-ca.yaml"; do
    [[ -d "$(dirname "$dest")" ]] || continue
    cat > "$dest" <<EOF
apiVersion: v1
kind: Secret
metadata:
  name: gardener-local-registry-ca
  namespace: garden
  labels:
    gardener.cloud/role: oci-ca-bundle
type: Opaque
stringData:
  bundle.crt: |
$(sed 's/^/    /' "$ca_crt")
EOF
  done
}

# Docker Desktop may not install vmnetd by default, but BIND needs it to bind privileged ports on the host's loopback IP.
check_docker_desktop_vmnetd() {
  if [[ "$OSTYPE" != "darwin"* ]]; then
    return
  fi
  if [[ "$(docker info --format '{{.OperatingSystem}}' 2>/dev/null)" != "Docker Desktop" ]]; then
    return
  fi
  if [[ ! -S /var/run/com.docker.vmnetd.sock ]]; then
    echo "> WARNING: Docker Desktop's privileged helper (vmnetd) is missing. Enable privileged port mapping in Docker Desktop settings before starting the local infrastructure." >&2
  fi
}

case "$COMMAND" in
  up)
    check_docker_desktop_vmnetd
    ensure_registry_tls
    docker compose -f "$INFRA_COMPOSE_FILE" up -d
    ;;
  down)
    docker compose -f "$INFRA_COMPOSE_FILE" down --volumes
    ;;
  cleanup-registry-ca)
    cleanup_registry_ca
    ;;
  ensure-registry-tls)
    ensure_registry_tls
    ;;
  write-registry-ca-secrets)
    write_registry_ca_secrets
    ;;
  *)
    echo "Unknown command: $COMMAND. Valid commands: ${VALID_COMMANDS[*]}" >&2
    exit 1
    ;;
esac
