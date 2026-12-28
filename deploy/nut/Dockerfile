# Build context is the repo root: docker build -f deploy/nut/Dockerfile .
FROM golang:1.27-alpine3.23 AS build
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -trimpath -o /out/nut-supervisor ./cmd/nut-supervisor

FROM alpine:3.25
RUN apk add --no-cache nut \
 && echo 'MODE=netserver' > /etc/nut/nut.conf
COPY deploy/nut/upsd.conf /etc/nut/
COPY --from=build /out/nut-supervisor /usr/local/bin/nut-supervisor
# Runs as root: the supervisor fixes config ownership and the drivers and
# upsd drop privileges to user nut themselves. ups.conf (from UPS_DIR) and
# upsd.users (from NUT_USER / NUT_PASSWORD) are rendered at start.
EXPOSE 3493
ENTRYPOINT ["/usr/local/bin/nut-supervisor"]
