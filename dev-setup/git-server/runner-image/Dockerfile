# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

FROM node:26-bookworm-slim@sha256:91800df00693b328158b9ed5ed77eb28d63afdba500fed37789eed57dc17e214 AS node-runtime
FROM mikefarah/yq:4.55.1@sha256:fa87b3ad7c976c0bed64906caf15d7038da29b47d70259a613aa7694de6dc71b AS yq

FROM ubuntu:26.04@sha256:a8417def3fc37c2d8cf513fe69ef871d415a45a27847779fae461c5047710edd

COPY --from=node-runtime /usr/local/bin/node /usr/local/bin/node
COPY --from=yq /usr/bin/yq /usr/local/bin/yq

RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install --no-install-recommends -y \
        bash \
        ca-certificates \
        coreutils \
        curl \
        docker.io \
        git \
        jq \
        libatomic1 \
        libstdc++6 \
        openssh-client \
        tar \
        unzip \
        wget \
        xz-utils \
        zip \
        zstd \
    && rm -rf /var/lib/apt/lists/* \
    && node --version \
    && docker --version \
    && yq --version

WORKDIR /workspace
