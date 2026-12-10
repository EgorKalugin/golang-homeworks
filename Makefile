GO_BIN = $(shell go env GOBIN GOPATH | awk 'NR == 1 && NF { print; exit } NR == 2 { sub(/:.*/, ""); print $$0 "/bin" }')
PROTO = proto/ledger/v1/ledger.proto
GATEWAY_PROTO_PACKAGE = 'Mledger/v1/ledger.proto=gateway/ledger/v1;ledgerv1'

.PHONY: build test migrate-up migrate-down compose-up compose-down logs proto

build:
	mkdir -p bin
	go -C hw2/ledger build -o ../../bin/ledger .
	go -C hw2/gateway build -o ../../bin/gateway .

test:
	go -C hw2/ledger test ./...
	go -C hw2/gateway test ./...

migrate-up migrate-down:
	@set -e; \
	if [ -z "$$DATABASE_URL" ] && [ -f .env ]; then . ./.env; fi; \
	: "$${DATABASE_URL:?set DATABASE_URL in .env or export it}"; \
	PATH="$$PATH:$(GO_BIN)" goose -dir hw2/ledger/migrations postgres "$$DATABASE_URL" $(@:migrate-%=%)

compose-up:
	docker compose up --build --wait

compose-down:
	docker compose down

logs:
	docker compose logs -f gateway db

proto:
	PATH="$$PATH:$(GO_BIN)" protoc -I ./proto \
		--go_out=./hw2/ledger --go_opt=paths=source_relative \
		--go-grpc_out=./hw2/ledger --go-grpc_opt=paths=source_relative \
		$(PROTO)
	PATH="$$PATH:$(GO_BIN)" protoc -I ./proto \
		--go_out=./hw2/gateway --go_opt=paths=source_relative --go_opt=$(GATEWAY_PROTO_PACKAGE) \
		--go-grpc_out=./hw2/gateway --go-grpc_opt=paths=source_relative --go-grpc_opt=$(GATEWAY_PROTO_PACKAGE) \
		$(PROTO)
