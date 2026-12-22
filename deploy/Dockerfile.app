# syntax=docker/dockerfile:1
# opini-app: web UI + worker CPU, untuk mesin yang hanya punya Docker (ADR-DOCKER-APP).
# Memuat yt-dlp (YouTube) dan worker Play Store (Node). Tanpa GPU/ONNX, Ollama, ffmpeg, maupun worker Python.
FROM golang:1.27.4-bookworm AS build
ARG TAILWIND_VERSION=v4.3.5
ARG TAILWIND_SHA256=e47695cee3f0d90623a91f3939b08bdee610eb5ad99340adff9d4145b284d6cc
ENV CGO_ENABLED=0
WORKDIR /src
RUN curl -fsSL --retry 3 -o /usr/local/bin/tailwindcss \
      "https://github.com/tailwindlabs/tailwindcss/releases/download/${TAILWIND_VERSION}/tailwindcss-linux-x64" \
 && echo "${TAILWIND_SHA256}  /usr/local/bin/tailwindcss" | sha256sum -c - \
 && chmod +x /usr/local/bin/tailwindcss
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN tailwindcss -i web/styles/app.css -o web/static/css/app.css --minify \
 && go build -trimpath -ldflags "-s -w -X github.com/opini-riset/opini/internal/config.Version=docker" -o /out/opini ./cmd/opini

# ---- alat kolektor tanpa akun ----
FROM golang:1.27.4-bookworm AS tools
ARG NODE_VERSION=v22.23.0
ARG NODE_SHA256=535eeb608ca1e0b71d49a0e36991d449d5f935fbb04eca61677519b010cd673a
ARG YTDLP_VERSION=2026.11.23
ARG YTDLP_SHA256=249ddb058234276bc449b9cd9492aad9f133bda5923c61a9e39983ae114ef17d
RUN set -eu; \
    curl -fsSL --retry 3 -o /tmp/node.tar.gz "https://nodejs.org/dist/${NODE_VERSION}/node-${NODE_VERSION}-linux-x64.tar.gz"; \
    echo "${NODE_SHA256}  /tmp/node.tar.gz" | sha256sum -c -; \
    mkdir /opt/node; tar -xzf /tmp/node.tar.gz -C /opt/node --strip-components=1; \
    curl -fsSL --retry 3 -o /usr/local/bin/yt-dlp "https://github.com/yt-dlp/yt-dlp/releases/download/${YTDLP_VERSION}/yt-dlp_linux"; \
    echo "${YTDLP_SHA256}  /usr/local/bin/yt-dlp" | sha256sum -c -; \
    chmod 755 /usr/local/bin/yt-dlp
WORKDIR /opt/opini/workers/playstore
COPY workers/playstore/package.json workers/playstore/package-lock.json workers/playstore/lib.mjs workers/playstore/playstore.mjs ./
RUN PATH=/opt/node/bin:$PATH npm ci --omit=dev --ignore-scripts --no-audit --no-fund

FROM debian:bookworm-slim
# Tanpa apt: sertifikat CA dan zona waktu disalin dari tahap build.
RUN useradd --uid 10001 --create-home opini && install -d -o opini -g opini -m 700 /data
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=build /out/opini /usr/local/bin/opini
COPY --from=tools /opt/node/bin/node /usr/local/bin/yt-dlp /usr/local/bin/
COPY --from=tools /opt/opini/workers /opt/opini/workers
COPY --chmod=755 deploy/app-entrypoint.sh /usr/local/bin/app-entrypoint
ENV OPINI_DATA=/data OPINI_WORKERS_DIR=/opt/opini/workers TZ=Asia/Jakarta
USER opini
# Beberapa default cache di kode berupa path E:\ yang di Linux menjadi nama relatif: arahkan ke volume.
WORKDIR /data
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["app-entrypoint"]
CMD ["serve", "--with-worker", "--listen", "0.0.0.0:8080"]
