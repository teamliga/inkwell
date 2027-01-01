# Go API + React SPA in one image, port 8080, non-root. Published for amd64 and
# arm64: both build stages run on the builder's own platform and the Go one
# cross-compiles, so the other platform's image needs no emulation.
FROM --platform=$BUILDPLATFORM node:26-alpine@sha256:5f34ae846dc28d3666d2929d94301a3cf79ca946c36f467525ee869dfb171e33 AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY internal ./internal
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /server .

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /server /server
COPY --from=web /web/dist /web
# For the nightly copy off the host (internal/jobs/offsite.go).
COPY --from=restic/restic:0.20.0@sha256:93999df80d4ac6cb148e82d2ef1fe6a81996f17ff535e772723538211b31555a /usr/bin/restic /usr/bin/restic
# The fixture league and cards, for SEED and `/server seed`.
COPY testdata/demo /testdata/demo
COPY testdata/lorcast /testdata/lorcast
ENV DATA_DIR=/data WEB_DIR=/web
# distroless nonroot starts in /home/nonroot; testdata is relative to /.
WORKDIR /
USER nonroot
EXPOSE 8080
ENTRYPOINT ["/server"]
