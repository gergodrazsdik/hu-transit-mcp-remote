# hu-transit-mcp: the MCP server as one static binary on distroless (ADR 0001).
# Base images by digest; Dependabot proposes new ones. Build with `just build`.

FROM docker.io/library/golang:1.27.5-trixie@sha256:523e75d7317f946a01ec5c2be132f9b54a7440a23c82cc1c05410652921e8001 AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local GOFLAGS=-mod=readonly
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd ./cmd
COPY internal ./internal
ARG VERSION=dev
RUN go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/hu-transit-mcp ./cmd/hu-transit-mcp

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
ARG VERSION=dev
ARG REVISION=unknown
LABEL org.opencontainers.image.title="hu-transit-mcp" \
      org.opencontainers.image.description="Remote MCP server for Budapest and Hungarian public transport (BKK FUTÁR)" \
      org.opencontainers.image.source="https://github.com/gergodrazsdik/hu-transit-mcp-remote" \
      org.opencontainers.image.licenses="MIT-0 AND MIT" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}"
COPY LICENSE NOTICE /licenses/
COPY --from=build /out/hu-transit-mcp /hu-transit-mcp
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/hu-transit-mcp"]
