FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/aegis-gateway ./cmd/aegis-gateway
FROM alpine:3.22
RUN addgroup -S aegis && adduser -S -G aegis aegis
COPY --from=build /out/aegis-gateway /usr/local/bin/aegis-gateway
COPY migrations /app/migrations
USER aegis
ENTRYPOINT ["/usr/local/bin/aegis-gateway"]
