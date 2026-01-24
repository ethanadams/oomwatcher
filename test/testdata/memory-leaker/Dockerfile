FROM golang:1.21-alpine AS builder
WORKDIR /app
COPY main.go .
RUN go build -o memory-leaker main.go

FROM alpine:latest
COPY --from=builder /app/memory-leaker /usr/local/bin/
EXPOSE 5999
CMD ["memory-leaker"]
