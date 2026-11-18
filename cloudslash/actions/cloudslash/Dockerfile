# CloudSlash GitHub Action - Docker Image
# This Dockerfile provides a standalone environment for running CloudSlash
# when composite actions are not suitable for your use case

FROM golang:1.21-alpine AS builder

# Install build dependencies
RUN apk add --no-cache git ca-certificates

# Set working directory
WORKDIR /src

# Copy go mod files for dependency caching
COPY go.mod go.sum ./
RUN go mod download

# Copy CloudSlash source code
COPY cmd/ ./cmd/

# Build CloudSlash CLI
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-s -w" \
    -a \
    -installsuffix cgo \
    -o /cloudslash \
    cmd/cloudslash-cli/main.go

# Build plugins
RUN mkdir -p /plugins
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-s -w" \
    -o /plugins/plugin-aws \
    cmd/cloudslash-plugin-aws/main.go
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-s -w" \
    -o /plugins/plugin-azure \
    cmd/cloudslash-plugin-azure/main.go
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-s -w" \
    -o /plugins/plugin-gcp \
    cmd/cloudslash-plugin-gcp/main.go
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-s -w" \
    -o /plugins/plugin-k8s \
    cmd/cloudslash-plugin-k8s/main.go

# Production image
FROM alpine:3.19

# Install runtime dependencies
RUN apk add --no-cache ca-certificates

# Copy CloudSlash binary
COPY --from=builder /cloudslash /usr/local/bin/cloudslash
COPY --from=builder /plugins /usr/local/lib/cloudslash/plugins

# Set permissions
RUN chmod +x /usr/local/bin/cloudslash
RUN mkdir -p /config /output logs

# Set working directory
WORKDIR /workspace

# Default command
ENTRYPOINT ["/usr/local/bin/cloudslash"]
