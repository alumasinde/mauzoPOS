# syntax=docker/dockerfile:1.7
# Mauzo POS server images, built from the repository root:
#
#   docker build -f deploy/Dockerfile --target api     -t mauzo-api .
#   docker build -f deploy/Dockerfile --target worker  -t mauzo-worker .
#   docker build -f deploy/Dockerfile --target migrate -t mauzo-migrate .
#   docker build -f deploy/Dockerfile --target web     -t mauzo-web .
#
# (deploy/docker-compose.yml builds all four.) Go binaries are static and run
# as a non-root user on distroless (no shell, no package manager); the web
# image is nginx serving the two static apps. No secrets are baked in:
# configuration comes from the environment at run time.

ARG GO_VERSION=1.26
ARG NODE_VERSION=22

# ---- Go build ---------------------------------------------------------------
FROM golang:${GO_VERSION}-bookworm AS gobuild
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY backend/ ./
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    set -eux; \
    for cmd in api worker migrate; do \
      CGO_ENABLED=0 GOOS=linux go build -trimpath \
        -ldflags "-s -w -X mauzo/internal/app.Version=${VERSION}" \
        -o /out/$cmd ./cmd/$cmd; \
    done; \
    mkdir -p /out/data/uploads

# ---- Go runtime base ----------------------------------------------------------
FROM gcr.io/distroless/static-debian12:nonroot AS gobase
ENV APP_ENV=production \
    HTTP_ADDR=:8080 \
    UPLOAD_DIR=/data/uploads
# Owned by the nonroot user so a fresh volume mounted here is writable.
COPY --from=gobuild --chown=65532:65532 /out/data /data
USER 65532:65532

FROM gobase AS api
COPY --from=gobuild /out/api /api
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=5s --start-period=20s --retries=3 CMD ["/api", "healthcheck"]
ENTRYPOINT ["/api"]

FROM gobase AS worker
COPY --from=gobuild /out/worker /worker
ENTRYPOINT ["/worker"]

FROM gobase AS migrate
COPY --from=gobuild /out/migrate /migrate
ENTRYPOINT ["/migrate"]
CMD ["up"]

# ---- Web apps (back office + platform admin) ----------------------------------
FROM node:${NODE_VERSION}-bookworm-slim AS webbuild
WORKDIR /src/frontend
RUN corepack enable
COPY frontend/ ./
RUN --mount=type=cache,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile && \
    pnpm --filter web --filter platform build

FROM nginx:1.27-alpine AS web
# templates/*.template are rendered with envsubst at start (official image).
COPY deploy/nginx/nginx.conf /etc/nginx/nginx.conf
COPY deploy/nginx/templates/ /etc/nginx/templates/
COPY deploy/nginx/snippets/ /etc/nginx/snippets/
COPY --from=webbuild /src/frontend/apps/web/build /srv/web
COPY --from=webbuild /src/frontend/apps/platform/build /srv/platform
EXPOSE 80 443
