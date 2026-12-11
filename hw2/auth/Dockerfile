FROM golang:1.27.1-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags "-s -w" -o /out/auth .

FROM alpine:3.24 AS runner
WORKDIR /app
COPY --from=builder /out/auth ./auth
USER 65534:65534
ENTRYPOINT ["./auth"]
