# The build stage
FROM golang:1.27 AS builder
WORKDIR /app

# Download packages first, so Docker can reuse them when only your code changes
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /api ./cmd/api

# The run stage
FROM scratch

# Needed for HTTPS calls to S3 and Mailtrap
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /api /api

# Don't run as root
USER 65532:65532

EXPOSE 8080
ENTRYPOINT ["/api"]
