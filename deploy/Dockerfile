# Minimal Rally server image containing only the static Go binary.
# Build from the repository root:
#   docker build -f deploy/Dockerfile --build-arg VERSION=0.1.0 -t rally:0.1.0 .
# Pass RALLY_KEY and runtime flags at container startup (see deploy/README.md).

FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine AS build
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -buildvcs=false \
    -ldflags="-s -w -buildid= -X github.com/DoNotBugPlz/rally/internal/cli.Version=${VERSION}" \
    -o /out/rally ./cmd/rally
RUN mkdir -p /out/data /out/tmp && chown 65532:65532 /out/data && chmod 1777 /out/tmp

FROM scratch
COPY --from=build /out/rally /rally
COPY --from=build --chown=65532:65532 /out/data /data
COPY --from=build /out/tmp /tmp
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/rally"]
