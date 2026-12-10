FROM golang:1.27.1-alpine AS builder
WORKDIR /src/gateway
COPY gateway/go.mod gateway/go.sum ./
COPY ledger/go.mod ledger/go.sum /src/ledger/
RUN go mod download
COPY gateway/ ./
COPY ledger/ /src/ledger/
RUN CGO_ENABLED=0 go build -ldflags "-s -w" -o /out/gateway .

FROM alpine:3.24 AS runner
WORKDIR /app
COPY --from=builder /out/gateway ./gateway
EXPOSE 8080
ENTRYPOINT ["./gateway"]
