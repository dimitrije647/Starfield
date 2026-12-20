# The seats' computer: Band (daemon, CLI, desktop), OpenCode, Claude Code, Go, Python and a
# private Docker daemon, run as the unprivileged user `factory`. Nothing from the operator's
# home is visible inside; see box/README.md.
FROM node:26-bookworm AS node
FROM golang:1.27-bookworm AS go

FROM ubuntu:24.04 AS band
ARG BAND_URL=https://downloads.band.ai/desktop/latest/linux/jam-amd64.AppImage
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl \
 && curl -fL -o /tmp/Band.AppImage "$BAND_URL" && chmod +x /tmp/Band.AppImage \
 && cd /opt && /tmp/Band.AppImage --appimage-extract >/dev/null && mv squashfs-root band && chmod -R a+rX,go-w band \
 && rm /tmp/Band.AppImage

FROM ubuntu:24.04
ENV DEBIAN_FRONTEND=noninteractive LANG=C.UTF-8 \
    WEBKIT_DISABLE_DMABUF_RENDERER=1 LIBGL_ALWAYS_SOFTWARE=1
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates curl git unzip jq less procps tini libatomic1 \
      python3 python3-venv python3-pip \
      docker.io docker-buildx iptables \
      libgtk-3-0t64 libnss3 libasound2t64 libgbm1 libegl1 libgl1 libgles2 dbus-x11 fonts-dejavu \
 && rm -rf /var/lib/apt/lists/*
# Playwright's browser system libraries, at the version the harness pins.
RUN python3 -m venv /tmp/pw && /tmp/pw/bin/pip install -q playwright==1.63.0 \
 && /tmp/pw/bin/playwright install-deps chromium && rm -rf /tmp/pw /var/lib/apt/lists/*

COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY --from=node /usr/local/lib/node_modules /usr/local/lib/node_modules
RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
 && ln -s ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx
COPY --from=go /usr/local/go /usr/local/go
ENV PATH=/usr/local/go/bin:$PATH

ARG OPENCODE_VERSION=2.6.5
ARG CLAUDE_CODE_VERSION=2.1.353
RUN npm install -g --allow-scripts=@opencode/cli,@anthropic-ai/claude-code \
      @opencode/cli@$OPENCODE_VERSION @anthropic-ai/claude-code@$CLAUDE_CODE_VERSION \
 && npm cache clean --force

COPY --from=band /opt/band /opt/band
RUN ln -s /opt/band/usr/bin/band /usr/local/bin/band \
 && ln -s /opt/band/usr/bin/jam /usr/local/bin/jam \
 && ln -s /opt/band/usr/bin/jamd /usr/local/bin/jamd \
 && printf '#!/bin/sh\nexec /opt/band/AppRun "$@"\n' > /usr/local/bin/band-desktop && chmod 755 /usr/local/bin/band-desktop

# No browser in the box: sign-in links are written to ~/open-urls.txt for the operator.
COPY xdg-open /usr/local/bin/xdg-open
RUN cp /usr/local/bin/xdg-open /opt/band/usr/bin/xdg-open

# uid 1000 so files in the mounted home belong to the operator on the host.
RUN userdel -r ubuntu 2>/dev/null; useradd -m -u 1000 -s /bin/bash -G docker factory
COPY entrypoint.sh /usr/local/sbin/entrypoint.sh
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/sbin/entrypoint.sh"]
CMD ["sleep", "infinity"]
