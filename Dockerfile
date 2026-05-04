FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /gotunnel-server ./cmd/server

FROM alpine:3.19
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=build /gotunnel-server /app/gotunnel-server
COPY configs/server.toml /app/server.toml
EXPOSE 7000 7001 7080
ENTRYPOINT ["/app/gotunnel-server", "-config", "/app/server.toml"]
