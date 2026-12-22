# syntax=docker/dockerfile:1
#
# Obelisk container image — the NAS-side "brain".
#
# The container catalogs, plans, builds packages, and MIRRORS to spinning drives.
# Hardware-in-the-loop workflows (tape/optical burning, the docking flow, SMART)
# belong on a NATIVE binary running next to the hardware — see the README.
#
# Multi-stage: a static CGO-free binary, then a tiny Alpine runtime that carries
# the three external tools the restore story depends on (tar, gpg, par2).

# ---- build ----------------------------------------------------------------
# The Go tag must equal the `toolchain` line in go.mod; CI checks this.
# Both base images are pinned by digest (the multi-arch index), so a build uses
# the exact bytes that were checked. With a digest the builder ignores the tag,
# so the tag below is written out and must be the Go version in go.mod; the CI
# script scripts/ci/go-version.sh fails when they differ. To move Go, change the
# tag and the digest together (docker buildx imagetools inspect
# golang:<version>-alpine).
FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=docker
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.appVersion=${VERSION}" -o /out/obelisk .

# ---- runtime --------------------------------------------------------------
# Alpine 3.24 is a supported release (security fixes until mid 2028).
FROM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf
# The whole restore story in three ubiquitous tools. `tar` on Alpine is GNU tar
# (supports --format=posix and -T); par2cmdline provides `par2`; gnupg `gpg`.
RUN apk add --no-cache tar gnupg par2cmdline ca-certificates wget

COPY --from=build /out/obelisk /usr/local/bin/obelisk

# /data  — catalog.json, config.json, daily backups (mount a persistent volume)
# /staging — scratch space for package builds (big + fast; can be ephemeral)
VOLUME ["/data", "/staging"]

EXPOSE 7821

# Binding 0.0.0.0 makes the UI reachable off-box, which the binary REFUSES unless
# an auth token is set (env OBELISK_AUTH_TOKEN or config.json auth_token). Set one.
# See README "One-time container initialization" for the explicit bootstrap,
# then normal startup on the same /data. Never add -init-config permanently here.
ENTRYPOINT ["obelisk"]
CMD ["-listen", "0.0.0.0:7821", "-data", "/data"]

# TODO(owner ruling): run as a non-root user here (USER). Held back because an
# existing /data volume is owned by root and would need a one-time ownership change.

# Readiness: /healthz needs no sign-in and answers only "ok".
HEALTHCHECK --interval=30s --timeout=5s --retries=3 \
  CMD wget -q -O- http://127.0.0.1:7821/healthz >/dev/null || exit 1
