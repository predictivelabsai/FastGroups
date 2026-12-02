# syntax=docker/dockerfile:1
# Multi-stage build: templ generate -> static, CGO-free Go binary (modernc.org/sqlite) -> small runtime image.
FROM golang:1.27-alpine AS build
WORKDIR /src
RUN go install github.com/a-h/templ/cmd/templ@v0.3.1100
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN templ generate && CGO_ENABLED=0 go test ./... && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/fastgroups .

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata curl && adduser -D -u 10001 app && mkdir -p /data && chown app /data
COPY --from=build /out/fastgroups /usr/local/bin/fastgroups
USER app
ENV PORT=8080 DATA_DIR=/data
VOLUME ["/data"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["fastgroups", "-healthcheck"]
ENTRYPOINT ["fastgroups"]
