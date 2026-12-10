# Build stage
FROM golang:1.22-alpine AS builder

WORKDIR /app
RUN apk add --no-cache git make

COPY backend/go.mod ./backend/
RUN cd backend && go mod download || true

COPY . .
RUN cd backend && go build -trimpath -ldflags="-s -w" -o /arvedeploy-api ./cmd/arvedeploy-api
RUN cd backend && go build -trimpath -ldflags="-s -w" -o /arvedeploy-worker ./cmd/arvedeploy-worker

# Final stage
FROM alpine:3.20

RUN apk add --no-cache \
    nginx \
    postgresql-client \
    certbot \
    tzdata \
    ca-certificates \
    && adduser -D -u 1000 arvedeploy

COPY --from=builder /arvedeploy-api /usr/local/bin/arvedeploy-api
COPY --from=builder /arvedeploy-worker /usr/local/bin/arvedeploy-worker

COPY deploy/nginx/arvedeploy.conf.tmpl /etc/nginx/templates/arvedeploy.conf.tmpl
COPY deploy/systemd/arvedeploy-api.service /etc/systemd/system/
COPY deploy/systemd/arvedeploy-worker.service /etc/systemd/system/

COPY dashboard/dist /opt/arvedeploy/dashboard

RUN mkdir -p /opt/arvedeploy/{releases,projects,nginx-sites} \
    && chown -R arvedeploy:arvedeploy /opt/arvedeploy

ENV ARVEDEPLOY_LISTEN_ADDR=0.0.0.0:8080 \
    ARVEDEPLOY_DATA_DIR=/var/lib/arvedeploy \
    ARVEDEPLOY_RELEASES_DIR=/var/lib/arvedeploy/releases \
    ARVEDEPLOY_PROJECTS_DIR=/var/lib/arvedeploy/projects \
    ARVEDEPLOY_NGINX_SITES_DIR=/etc/nginx/sites-enabled \
    ARVEDEPLOY_ACCESS_MODE=both \
    ARVEDEPLOY_SSL_MODE=auto \
    ARVEDEPLOY_BUILD_CONCURRENCY=2 \
    ARVEDEPLOY_APPLY_CONCURRENCY=1 \
    ARVEDEPLOY_MAX_ARTIFACT_BYTES=268435456 \
    ARVEDEPLOY_MIN_FREE_DISK_BYTES=2147483648 \
    ARVEDEPLOY_MIN_FREE_MEM_BYTES=268435456

EXPOSE 80 443 8080

ENTRYPOINT ["/usr/local/bin/arvedeploy-api"]