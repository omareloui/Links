# The build stage runs on the builder's platform and cross-compiles (pure Go).
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
RUN go install github.com/a-h/templ/cmd/templ@v0.3.1020
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG GIT_SHA=dev TARGETOS TARGETARCH
RUN templ generate && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.commit=${GIT_SHA}" -o /out/links ./cmd/links

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/links /links
ENV APP_ENV=production DB_PATH=/data/links.db PORT=3000
# 1001: the owner of the app data dirs on the pantheon host.
USER 1001:1001
VOLUME /data
EXPOSE 3000
ENTRYPOINT ["/links"]
