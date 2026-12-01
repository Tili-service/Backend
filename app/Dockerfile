FROM golang:alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod tidy
RUN go install github.com/swaggo/swag/cmd/swag@latest
COPY . .
RUN swag init --generalInfo cmd/main.go --output docs
RUN CGO_ENABLED=0 GOOS=linux go build -o tili-backend cmd/main.go

FROM migrate/migrate:v4.17.1 AS migrate-cli

FROM alpine:latest
WORKDIR /app

COPY --from=migrate-cli /usr/local/bin/migrate /usr/local/bin/migrate
COPY --from=builder /app/database/migrations ./migrations
COPY entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh
RUN apk --no-cache add ca-certificates && update-ca-certificates
COPY --from=builder /app/tili-backend .
COPY --from=builder /app/html ./html
EXPOSE 8000
CMD ["/entrypoint.sh"]