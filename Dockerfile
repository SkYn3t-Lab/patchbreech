# The build needs no network beyond pulling the Go image: there are no
# third-party modules to download.
FROM golang:1.27.2-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /patchbreech ./cmd/patchbreech \
    && mkdir -m 1777 /scratch-tmp \
    && mkdir -m 700 /scratch-data && chown 65532:65532 /scratch-data

# Nothing but the binary, the certificate bundle for registry and portal TLS,
# an empty /tmp for the heartbeat file and an empty /data for a portal's
# state: no shell, no package manager, no libc.
FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /scratch-tmp /tmp
COPY --from=build --chown=65532:65532 /scratch-data /data
COPY --from=build /patchbreech /patchbreech
# The health check is for the updater and the agent, which keep a heartbeat.
# A portal container should turn it off and run as user 65532, which owns
# /data; the updater needs the Docker socket and so runs as root.
HEALTHCHECK --interval=60s --timeout=5s --start-period=10s --retries=3 CMD ["/patchbreech", "--health-check"]
ENTRYPOINT ["/patchbreech"]
