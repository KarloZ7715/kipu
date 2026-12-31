FROM golang:1.26-alpine AS build
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/api ./cmd/business

# Applies migrations as kipu_migrator. Same goose build as CI.
FROM alpine:3 AS migrate
ADD --chmod=0755 --checksum=sha256:82d5818c1f33a28396822ce6bbaa18d05ee1c4591ed4b2257a2395743f2d12b5 \
  https://github.com/pressly/goose/releases/download/v3.30.2/goose_linux_x86_64 /usr/local/bin/goose
COPY backend/migrations /migrations
USER nobody
ENTRYPOINT ["goose", "-dir", "/migrations"]
CMD ["up"]

FROM alpine:3 AS api
COPY --from=build /out/ /usr/local/bin/
USER nobody
EXPOSE 8080
CMD ["api"]
