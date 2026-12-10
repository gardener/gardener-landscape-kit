# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

FROM node:26-bookworm-slim@sha256:c54438ba7af5c051f986abcbd084d07111a0c442343f3c27941806a4dddcb57c AS node-runtime
FROM mikefarah/yq:4.54.3@sha256:7834187596ad56fd5a81436114e0b0b9dd54c91bb43946d1f7145b2be5f9c3d2 AS yq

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
