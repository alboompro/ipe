# Dashboard stage. The static files are copied into the Go embed directory
# before the binary is compiled, so the panel ships inside the same image.
FROM node:22-alpine AS dashboard

WORKDIR /dashboard

COPY dashboard/package.json dashboard/package-lock.json ./
RUN npm ci

COPY dashboard/ .
RUN npm run build

# Build stage
FROM golang:alpine AS builder

WORKDIR /build

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=dashboard /dashboard/dist ./observe/dist

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o ipe ./cmd

# Runner Stage
FROM alpine:latest

RUN apk add --no-cache ca-certificates

COPY --from=builder /build/ipe /bin/ipe

RUN chmod +x /bin/ipe

EXPOSE 8080
EXPOSE 4433
EXPOSE 9090

CMD ["/bin/ipe", "--config", "/config/config.yml"]
