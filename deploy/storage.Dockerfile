FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/aegis-storage ./cmd/aegis-storage
FROM alpine:3.22
RUN addgroup -S aegis && adduser -S -G aegis aegis && mkdir -p /data && chown aegis:aegis /data
COPY --from=build /out/aegis-storage /usr/local/bin/aegis-storage
USER aegis
ENTRYPOINT ["/usr/local/bin/aegis-storage"]
