FROM golang:1.22-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/knit-signal ./cmd/server

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY --from=builder /out/knit-signal /usr/local/bin/knit-signal
ENV PORT=8080
ENV ENABLE_RELAY=true
EXPOSE 8080
CMD ["/usr/local/bin/knit-signal"]
