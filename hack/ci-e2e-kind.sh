#!/usr/bin/env bash
#
# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

set -o nounset
set -o pipefail
set -o errexit

source "${GARDENER_HACK_DIR}/ci-common.sh"
source "$(dirname "${BASH_SOURCE[0]}")/ci-common.sh"

clamp_mss_to_pmtu

glk_ensure_local_gardener_cloud_hosts

# test setup
glk_configure_runner_job_image
glk_configure_flux_images
make kind-up

glk_ensure_registry_ca_trusted

make e2e-prepare

# export all container logs and events after test execution
trap "
  ( export_artifacts "glk-single" )
  ( export_resource_yamls_for garden )
  ( export_forgejo_runner_logs  )
  ( make kind-down )
" EXIT

make test-e2e-local
