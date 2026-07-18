FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /shadow-gateway ./cmd/shadow-gateway

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=build /shadow-gateway /app/shadow-gateway
COPY configs/config.yaml /app/configs/config.yaml
EXPOSE 8080
ENTRYPOINT ["/app/shadow-gateway", "-config", "/app/configs/config.yaml"]
