# The build needs no network beyond pulling the Go image: there are no
# third-party modules to download.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /patchbreech . \
    && mkdir -m 1777 /scratch-tmp

# Nothing but the binary, the certificate bundle for registry TLS and an
# empty /tmp for the heartbeat file: no shell, no package manager, no libc.
FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /scratch-tmp /tmp
COPY --from=build /patchbreech /patchbreech
HEALTHCHECK --interval=60s --timeout=5s --start-period=10s --retries=3 CMD ["/patchbreech", "--health-check"]
ENTRYPOINT ["/patchbreech"]
