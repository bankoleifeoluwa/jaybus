# syntax=docker/dockerfile:1
# Single-container image: the Go API plus the built web app, served from one origin (used by Render).
# The separate backend/ and frontend/ Dockerfiles remain for the docker-compose deployment.

FROM node:22-alpine AS web
WORKDIR /app
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ .
RUN npm run build

FROM golang:1.26-alpine AS api
WORKDIR /src
RUN apk add --no-cache ca-certificates
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=api /out/server /server
COPY --from=web /app/dist /web
ENV APP_ENV=production WEB_DIR=/web
USER nonroot:nonroot
# Render injects PORT (default 10000); the server binds to it automatically.
EXPOSE 10000
ENTRYPOINT ["/server"]
CMD ["serve"]
