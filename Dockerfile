# syntax=docker/dockerfile:1

FROM node:22-alpine AS frontend-builder
WORKDIR /src/frontend
COPY frontend/package*.json ./
RUN npm install
COPY frontend/ ./
RUN npm run typecheck && npm run build

FROM golang:1.26-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend-builder /src/internal/webui/dist ./internal/webui/dist
ARG VERSION=0.1.0
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X github.com/zarya8096-max/nero-sandbox/internal/app.Version=${VERSION}" -o /out/nero ./cmd/nero

FROM alpine:3.21
RUN addgroup -S nero && adduser -S -G nero -u 10001 nero \
    && mkdir -p /data && chown -R nero:nero /data
COPY --from=go-builder /out/nero /usr/local/bin/nero
USER nero
WORKDIR /data
ENV NERO_DATA_DIR=/data
EXPOSE 8787
ENTRYPOINT ["/usr/local/bin/nero"]
CMD ["serve", "--host", "0.0.0.0", "--port", "8787"]
