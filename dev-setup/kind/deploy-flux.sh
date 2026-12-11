#!/usr/bin/env bash

# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

set -o errexit
set -o pipefail

source $(dirname ${0})/common.sh

fluxSystemDir="${WORK_DIR}/test-landscape/flux/flux-system"

ensure_flux_secret() {
  echo "🔐 Ensuring Flux secret updated"

  secret_yaml="${WORK_DIR}/test-landscape/flux/flux-system/git-sync-secret.yaml"

  cat > "${secret_yaml}" <<EOF
apiVersion: v1
kind: Secret
metadata:
  name: flux-system
  namespace: flux-system
stringData:
  password: testtest
  username: gitops
EOF
}

ensure_flux_deployment() {
  echo "🚀 Ensuring Flux is deployed"
  kubectl_glk_apply -f "${fluxSystemDir}/gotk-components.yaml"
  kubectl_glk_apply -f "${fluxSystemDir}/git-sync-secret.yaml"
  kubectl_glk_apply -k "${fluxSystemDir}"
  if [ "${BUILD_FLUX_IMAGES_LOCAL:-false}" == "true" ]; then
    kubectl_glk -n flux-system rollout status \
      deployment/source-controller deployment/helm-controller \
      deployment/kustomize-controller deployment/notification-controller --timeout=5m
  fi
}

ensure_flux_secret
ensure_flux_deployment
