# The build needs no network beyond pulling the Go image: there are no
# third-party modules to download.
FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
COPY docs/embed.go docs/openapi.json ./docs/
COPY tools/sign ./tools/sign
COPY release ./release
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /patchbreech ./cmd/patchbreech \
    && mkdir /programs \
    && for t in linux/amd64 linux/arm64 freebsd/amd64 windows/amd64 darwin/amd64 darwin/arm64 openbsd/amd64 netbsd/amd64 dragonfly/amd64 illumos/amd64 solaris/amd64; do \
         ext=; [ "${t%/*}" = windows ] && ext=.exe; \
         CGO_ENABLED=0 GOOS=${t%/*} GOARCH=${t#*/} go build -trimpath -buildvcs=false -ldflags="-s -w" -o /programs/patchbreech-${t%/*}-${t#*/}$ext ./cmd/patchbreech || exit 1; \
       done \
    && if go run ./tools/sign check release/programs.signed /programs; then cp release/programs.signed /programs/; \
       else echo "these programs are not the signed ones: agents take them only when you sign them yourself, see docs/INSTALL.md"; fi \
    && mkdir -m 1777 /scratch-tmp \
    && mkdir -m 700 /scratch-data && chown 65532:65532 /scratch-data

# Nothing but the binary, the certificate bundle for registry and portal TLS,
# an empty /tmp for the heartbeat file, an empty /data for a portal's state
# and /programs, the program built for each system, which a portal started
# with "--programs /programs" hands out: no shell, no package manager, no
# libc.
FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /scratch-tmp /tmp
COPY --from=build --chown=65532:65532 /scratch-data /data
COPY --from=build /patchbreech /patchbreech
COPY --from=build /programs /programs
# The health check is for the updater and the agent, which keep a heartbeat.
# A portal container should turn it off and run as user 65532, which owns
# /data; the updater needs the Docker socket and so runs as root.
HEALTHCHECK --interval=60s --timeout=5s --start-period=10s --retries=3 CMD ["/patchbreech", "--health-check"]
ENTRYPOINT ["/patchbreech"]
