# Build context is the repo root: docker build -f backend/Dockerfile .
FROM golang:1.27-alpine3.23 AS build
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -trimpath -o /out/sentinel ./cmd/sentinel

FROM alpine:3.25
RUN apk add --no-cache ca-certificates
COPY --from=build /out/sentinel /usr/local/bin/sentinel
# Runs as root on purpose: simplest way to write the shared named volumes.
EXPOSE 8080
HEALTHCHECK CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/sentinel"]
