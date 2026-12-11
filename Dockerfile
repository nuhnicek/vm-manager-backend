# syntax=docker/dockerfile:1
#
# Lab411 server image: Go API + the web frontend, served from one origin.
# The frontend comes from the vm-manager repository via a named build context:
#
#   docker build --build-context frontend=../vm-manager/frontend -t lab411 .
#
# (deploy/docker-compose.yml passes it automatically.)

FROM node:20-alpine AS web
WORKDIR /src
COPY --from=frontend package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY --from=frontend index.html vite.config.ts tsconfig.json tsconfig.node.json ./
COPY --from=frontend src ./src
COPY --from=frontend wailsjs ./wailsjs
RUN npm run build

FROM golang:1.27-alpine AS api
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/lab411 ./cmd/main

FROM alpine:3.22
# openssh-client: CVE lab containers are configured on the Proxmox node over SSH.
RUN apk add --no-cache ca-certificates openssh-client tzdata \
 && adduser -D -u 10001 lab411
COPY --from=api /out/lab411 /usr/local/bin/lab411
COPY --from=web /src/dist /srv/frontend
ENV FRONTEND_DIR=/srv/frontend \
    GIN_MODE=release \
    PORT=:8080 \
    TZ=Europe/Prague
USER lab411
WORKDIR /home/lab411
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/lab411"]
