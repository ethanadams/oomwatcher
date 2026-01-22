FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS builder

ARG TARGETOS
ARG TARGETARCH

WORKDIR /app

# Copy go mod files
COPY go.mod ./
# Download dependencies (none currently, but good practice)
RUN go mod download

# Copy source code
COPY . .

# Build the binary
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -ldflags="-w -s" -o /oomwatcher ./cmd/oomwatcher

# Final stage - minimal image
FROM alpine:3.19

RUN apk --no-cache add ca-certificates

COPY --from=builder /oomwatcher /oomwatcher

# Create dumps directory
RUN mkdir -p /dumps

ENTRYPOINT ["/oomwatcher"]
