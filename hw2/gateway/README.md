# Gateway

Gateway checks gRPC readiness at `LEDGER_ADDR` and `AUTH_ADDR` before
starting its HTTP listener. It verifies the bearer JWT, sends the verified
user ID to Ledger over gRPC and forwards the HTTP context and deadline.
Business operations use Ledger. Registration and login use Auth.

- [Docker Compose and configuration](../../README.md)
- [OpenAPI](../openapi.yaml)
- [cURL examples and error codes](../README.md)

The HTTP tests use an in-memory gRPC connection. Run them from the repository root.

```sh
go -C hw2/gateway test -race -cover ./...
```
