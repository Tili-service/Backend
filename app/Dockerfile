FROM golang:alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod tidy
RUN go install github.com/swaggo/swag/cmd/swag@latest
COPY . .
RUN swag init --generalInfo cmd/main.go --output docs
RUN go build -o tili-backend cmd/main.go

FROM alpine:latest
WORKDIR /app
RUN apk --no-cache add ca-certificates && update-ca-certificates
COPY --from=builder /app/tili-backend .
COPY --from=builder /app/html ./html
EXPOSE 8000
CMD ["./tili-backend"]