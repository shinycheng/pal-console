FROM node:24-bookworm-slim@sha256:57701ab7c5e907b8a28c043c4ae5dad66156fc2016bc05602f07d688cf2c0202 AS ui
WORKDIR /source/web
COPY web/package*.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS build
WORKDIR /source
ENV GOTOOLCHAIN=local CGO_ENABLED=0 GOMAXPROCS=4
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/embed.go ./web/
COPY --from=ui /source/web/dist ./web/dist
RUN go test -timeout 2m ./... && go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o /out/pal-console ./cmd/pal-console
RUN mkdir -p /rootfs/data && chmod 0700 /rootfs/data && chown 10001:10001 /rootfs/data

FROM scratch
LABEL org.opencontainers.image.title="Pal Console" org.opencontainers.image.version="0.3.1-rc.2"
COPY --from=build /rootfs/ /
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/pal-console /pal-console
COPY licenses/ /licenses/
COPY NOTICE /NOTICE
USER 10001:10001
ENV PANEL_DATA=/data/panel PANEL_LISTEN=0.0.0.0:8080
EXPOSE 8080/tcp
STOPSIGNAL SIGTERM
HEALTHCHECK --interval=20s --timeout=5s --start-period=8s --retries=3 CMD ["/pal-console","health"]
ENTRYPOINT ["/pal-console"]
