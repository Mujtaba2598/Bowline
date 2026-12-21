# syntax=docker/dockerfile:1
FROM node:24-alpine AS web
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.27-alpine AS go
WORKDIR /src
RUN apk add --no-cache git
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X github.com/Mujtaba2598/Bowline/pkg/version.Version=0.1.0" \
    -o /out/bowline-apiserver ./cmd/bowline-apiserver \
 && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/bowline-agent ./cmd/bowline-agent \
 && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/bowlinectl ./cmd/bowlinectl

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tini && adduser -D -u 10001 bowline
WORKDIR /app
COPY --from=go /out/ /app/bin/
COPY --from=web /src/web/dist /app/web
USER bowline
ENV BOWLINE_DATA_DIR=/data
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["/sbin/tini","--"]
CMD ["/app/bin/bowline-apiserver","--data-dir","/data","--listen",":8080","--web-dir","/app/web","--log-format","json"]
