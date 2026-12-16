# Build from the repository root:
#   docker build -f services/ticketing/Dockerfile .
FROM golang:1.27.5-alpine3.25 AS builder

WORKDIR /src

# Download Go modules first so source edits reuse the cached dependency layer.
COPY go.mod go.sum ./
RUN go mod download

# Copy only shared libs, generated contracts, and this service to preserve isolation.
COPY libs/ libs/
COPY gen/ gen/
COPY services/ticketing/ services/ticketing/

RUN CGO_ENABLED=0 GOOS=linux go build -p 1 -trimpath -o /out/ticketing-api ./services/ticketing/cmd/api \
    && CGO_ENABLED=0 GOOS=linux go build -p 1 -trimpath -o /out/ticketing-worker ./services/ticketing/cmd/worker

FROM alpine:3.25

RUN apk add --no-cache ca-certificates wget \
    && adduser -D -H -u 10001 appuser

COPY --from=builder /out/ticketing-api /usr/local/bin/ticketing-api
COPY --from=builder /out/ticketing-worker /usr/local/bin/ticketing-worker

USER appuser
EXPOSE 8080 9090

ENTRYPOINT ["/usr/local/bin/ticketing-api"]
