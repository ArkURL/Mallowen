# syntax=docker/dockerfile:1

# The relay loads MyGo's SQLite module, a shared library published per
# platform. The build downloads the one for the target architecture and ships
# it next to the binary, where the loader looks first. The URLs and hashes
# come from
# github.com/egoist/mygo/plugins/sqlite/internal/sqlitecore/mygo-plugin.json
# and must match the mygo version in go.mod.
FROM golang:1.27-bookworm AS build

WORKDIR /src
COPY protocol ./protocol
COPY go.mod go.sum ./
RUN go mod download
COPY . .

# TARGETARCH is set by BuildKit; fall back to the machine's architecture so a
# plain docker build works too.
ARG TARGETARCH
RUN set -eux; \
    mkdir -p /out; \
    arch="${TARGETARCH}"; \
    if [ -z "${arch}" ]; then arch="$(uname -m)"; fi; \
    case "${arch}" in \
      x86_64|amd64) arch=amd64 ;; \
      aarch64|arm64) arch=arm64 ;; \
      *) echo "unsupported architecture: ${arch}" >&2; exit 1 ;; \
    esac; \
    echo "${arch}" > /out/arch; \
    CGO_ENABLED=0 GOOS=linux GOARCH="${arch}" go build -trimpath -ldflags "-s -w" -o /out/mallowen-sync ./cmd/mallowen-sync

RUN set -eux; \
    arch="$(cat /out/arch)"; \
    case "${arch}" in \
      amd64) \
        url="https://github.com/egoist/mygo/releases/download/native-sqlitecore/Sqlitecore-linux-amd64-81aad721b6fd.so"; \
        sha="81aad721b6fd3673bca25436d9521b2896e4b01e75fa6d41af1b52cd1485fd33" ;; \
      arm64) \
        url="https://github.com/egoist/mygo/releases/download/native-sqlitecore/Sqlitecore-linux-arm64-2a0725d65873.so"; \
        sha="2a0725d6587388fefe3f04b28f9eafbd66b2f67aa6d413f89aee32238d1ff4ef" ;; \
    esac; \
    apt-get update; \
    apt-get install -y --no-install-recommends ca-certificates curl; \
    curl -fsSL "${url}" -o /out/libSqlitecore.so; \
    echo "${sha}  /out/libSqlitecore.so" | sha256sum -c -

FROM debian:bookworm-slim

RUN set -eux; \
    apt-get update; \
    apt-get install -y --no-install-recommends ca-certificates tzdata; \
    rm -rf /var/lib/apt/lists/*; \
    useradd --system --uid 10001 --home-dir /data --shell /usr/sbin/nologin mallowen; \
    install -d -o mallowen -g mallowen /data

COPY --from=build /out/mallowen-sync /usr/local/bin/mallowen-sync
COPY --from=build /out/libSqlitecore.so /usr/local/bin/libSqlitecore.so

USER mallowen
WORKDIR /data
VOLUME ["/data"]
EXPOSE 8787

# Database, blobs and automatic backups all live on the volume. Leave
# MALLOWEN_SYNC_TOKEN unset to have the first run print a device token; set it
# to choose one.
ENTRYPOINT ["/usr/local/bin/mallowen-sync"]
CMD ["-addr", "0.0.0.0:8787", \
     "-db", "/data/mallowen-sync.db", \
     "-blobs", "/data/blobs", \
     "-backup-dir", "/data/backups"]