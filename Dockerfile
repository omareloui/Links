FROM golang:1.27-alpine AS build
WORKDIR /src
RUN go install github.com/a-h/templ/cmd/templ@v0.3.1020
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN templ generate && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/links ./cmd/links

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/links /links
ENV APP_ENV=production DB_PATH=/data/links.db PORT=3000
VOLUME /data
EXPOSE 3000
ENTRYPOINT ["/links"]
