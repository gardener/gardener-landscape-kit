#!/usr/bin/env bash

# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

set -o errexit
set -o pipefail

source $(dirname ${0})/common.sh

devDir="${REPO_ROOT}/dev"

ensure_gardener_dir() {
  gardenerVersion=$(go list -m -f "{{.Version}}" github.com/gardener/gardener)

  cd "${devDir}"
  existingVersion=""
  if [ -f gardener/local/VERSION ]; then
    existingVersion=$(cat gardener/local/VERSION || echo "")
  fi

  if [[ "$existingVersion" == "$gardenerVersion" && -d gardener/pkg/apis && -f gardener/hack/tools/go.mod ]]; then
    echo "✅ Gardener repository already at version: ${gardenerVersion}, skipping copying."
  else
    rm -rf gardener
    echo "💾 Copying Gardener version: ${gardenerVersion}"
    cp -r  $(go list -m -f "{{.Dir}}" github.com/gardener/gardener) gardener
    chmod -R u+w gardener
    cp -r  $(go list -m -f "{{.Dir}}" github.com/gardener/gardener/pkg/apis) apis
    chmod -R u+w apis
    mv apis gardener/pkg/apis
    cp -r $(go list -m -f "{{.Dir}}" github.com/gardener/gardener/hack/tools) hack-tools
    chmod -R u+w hack-tools
    mv hack-tools gardener/hack/tools
    chmod u+x gardener/hack/*.sh
    chmod u+x gardener/dev-setup/*.sh
    mkdir gardener/local
    echo "$gardenerVersion" > gardener/local/VERSION
  fi
}

skaffold_build_and_push_provider_local() {
  cd "${devDir}/gardener"
  BUILD_DATE=$(date '+%Y-%m-%dT%H:%M:%S%z' | sed 's/\([0-9][0-9]\)$$/:\1/g')
  export LD_FLAGS=$("${devDir}/gardener/hack/get-build-ld-flags.sh" k8s.io/component-base ${devDir}/gardener/VERSION Gardener $BUILD_DATE)
  # speed-up skaffold deployments by building all images concurrently
  export SKAFFOLD_BUILD_CONCURRENCY=0
  # build the images for the platform matching the nodes of the active kubernetes cluster, even in `skaffold build`, which doesn't enable this by default
  export SKAFFOLD_CHECK_CLUSTER_NODE_PLATFORMS=true
  export SKAFFOLD_DEFAULT_REPO=glk-registry.local.gardener.cloud:6001
  export SKAFFOLD_PUSH=true
  export SOURCE_DATE_EPOCH=$(date -d $BUILD_DATE +%s)
  export GARDENER_VERSION=$(cat VERSION)

  sed "s/- registry.local.gardener.cloud:5001/- glk-registry.local.gardener.cloud:6001/g" dev-setup/skaffold-operator.yaml |\
    sed "s/push-helm.sh/push-helm-patched.sh/g" > dev-setup/skaffold-operator-patched.yaml

  sed 's/"registry.local.gardener.cloud:5001"/"glk-registry.local.gardener.cloud:6001"/g' hack/push-helm.sh > hack/push-helm-patched.sh
  chmod +x hack/push-helm-patched.sh

  echo "🚀 Building and pushing provider-local images with Skaffold"
  skaffold build -f dev-setup/skaffold-operator-patched.yaml -m provider-local --file-output=local/build-output.json
  echo "✅ Built and pushed provider-local images with Skaffold"
}

generate_extension_yaml() {
  tmpDir="${devDir}/gardener/local/provider-local"
  rm -rf "${tmpDir}"
  mkdir -p "${tmpDir}"
  # The upstream kustomization may reference secret-registry-ca.yaml (added in g/g v1.153.0).
  # Generate it before copying so it is present when kustomize resolves the component.
  "$(dirname "$0")/../infra.sh" write-registry-ca-secrets
  cp -r "${devDir}/gardener/dev-setup/extensions/provider-local/components/extension/" "${tmpDir}"
  patch_file="${tmpDir}/extension/patch-extension-prow.yaml"
  cat <<EOF > "$patch_file"
  apiVersion: operator.gardener.cloud/v1alpha1
  kind: Extension
  metadata:
    name: provider-local
  spec:
    deployment:
      extension:
        values: {}
EOF
  kubectl kustomize "${tmpDir}/extension" > ${tmpDir}/extension.yaml

  declare -A dict
  dict["local-skaffold/gardener-extension-provider-local/charts/extension"]=":v0.0.0"
  dict["local-skaffold/gardener-extension-admission-local/charts/runtime"]=":v0.0.0"
  dict["local-skaffold/gardener-extension-admission-local/charts/application"]=":v0.0.0"
  dict["local-skaffold/machine-controller-manager-provider-local"]=""

  for v in "${!dict[@]}"
  do
    suffix=${dict[$v]}
    ref=$(yq -r ".builds[] | select(.imageName == \"$v\") | .tag" "${devDir}/gardener/local/build-output.json")
    yq eval --inplace "(.. | select(. == \"$v$suffix\")) = \"$ref\"" ${tmpDir}/extension.yaml
  done

  admissionRef=$(yq -r '.builds[] | select(.imageName == "local-skaffold/gardener-extension-admission-local") | .tag | sub("@.+"; "")' "${devDir}/gardener/local/build-output.json")
  yq eval --inplace ".spec.deployment.admission.values.image = \"$admissionRef\"" ${tmpDir}/extension.yaml
  extRef=$(yq -r '.builds[] | select(.imageName == "local-skaffold/gardener-extension-provider-local") | .tag | sub("@.+"; "")' "${devDir}/gardener/local/build-output.json")
  yq eval --inplace ".spec.deployment.extension.runtimeClusterValues.image = \"$extRef\"" ${tmpDir}/extension.yaml
  yq eval --inplace ".spec.deployment.extension.values.image = \"$extRef\"" ${tmpDir}/extension.yaml

  echo "✅ Generated extension.yaml for provider-local"
}

update_component() {
  componentDir="${devDir}/e2e/test-landscape/components/provider-local"
  mkdir -p "${componentDir}"
  cp "${devDir}/gardener/local/provider-local/extension.yaml" "${componentDir}"

  cat <<EOF > "${componentDir}/kustomization.yaml"
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
- extension.yaml
EOF

  sourceKind=$(yq 'if .repositories.landscape.ociRepositoryRef != null then "OCIRepository" else "GitRepository" end' "${WORK_DIR}/base/landscapekitconfiguration.yaml")

  cat <<EOF > "${componentDir}/flux-kustomization.yaml"
apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: provider-local
  namespace: garden
spec:
  path: components/provider-local
  prune: true
  interval: 2m
  timeout: 30s # Necessary to not block reconciliation of the other kustomizations on initial creation, when gardener-operator is not present yet.
  sourceRef:
    kind: ${sourceKind}
    name: flux-system
    namespace: flux-system
  dependsOn:
  - name: gardener-operator
    namespace: garden
EOF

  glk generate landscape -c "${WORK_DIR}/base/landscapekitconfiguration.yaml" "${WORK_DIR}/test-landscape"

  cd "${WORK_DIR}/test-landscape"
  git add .glk components/provider-local components/kustomization.yaml
  git commit -m "Update provider-local" || echo "No changes to commit"
  git push
  echo "✅ Updated component provider-local"
}

ensure_gardener_dir
skaffold_build_and_push_provider_local
generate_extension_yaml
update_component
