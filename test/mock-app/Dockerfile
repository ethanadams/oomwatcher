FROM golang:1.21-alpine AS builder
WORKDIR /app
COPY main.go .
RUN go build -o mock-app main.go

FROM alpine:latest
COPY --from=builder /app/mock-app /usr/local/bin/
EXPOSE 5999
CMD ["mock-app"]
