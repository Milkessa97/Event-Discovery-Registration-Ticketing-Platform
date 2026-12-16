# Build from the repository root:
#   docker build -f services/core/Dockerfile .
FROM golang:1.27.5-alpine3.25 AS builder

WORKDIR /src

# Download Go modules first so source edits reuse the cached dependency layer.
COPY go.mod go.sum ./
RUN go mod download

# Copy only shared libs, generated contracts, and this service to preserve isolation.
COPY libs/ libs/
COPY gen/ gen/
COPY services/core/ services/core/

RUN CGO_ENABLED=0 GOOS=linux go build -p 1 -trimpath -o /out/core-api ./services/core/cmd/api \
    && CGO_ENABLED=0 GOOS=linux go build -p 1 -trimpath -o /out/core-worker ./services/core/cmd/worker

FROM alpine:3.25

RUN apk add --no-cache ca-certificates wget \
    && adduser -D -H -u 10001 appuser

COPY --from=builder /out/core-api /usr/local/bin/core-api
COPY --from=builder /out/core-worker /usr/local/bin/core-worker

USER appuser
EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/core-api"]
