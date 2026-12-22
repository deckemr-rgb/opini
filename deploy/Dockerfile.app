# syntax=docker/dockerfile:1
# opini-app: web UI + worker CPU, untuk mesin yang hanya punya Docker (ADR-DOCKER-APP).
# Tidak memuat GPU/ONNX, Ollama, ffmpeg, yt-dlp, maupun worker Python/Node.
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

FROM debian:bookworm-slim
# Tanpa apt: sertifikat CA dan zona waktu disalin dari tahap build.
RUN useradd --uid 10001 --create-home opini && install -d -o opini -g opini -m 700 /data
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=build /out/opini /usr/local/bin/opini
COPY --chmod=755 deploy/app-entrypoint.sh /usr/local/bin/app-entrypoint
ENV OPINI_DATA=/data TZ=Asia/Jakarta
USER opini
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["app-entrypoint"]
CMD ["serve", "--with-worker", "--listen", "0.0.0.0:8080"]
