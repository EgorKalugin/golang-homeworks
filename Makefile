GO_BIN = $(shell go env GOBIN GOPATH | awk 'NR == 1 && NF { print; exit } NR == 2 { sub(/:.*/, ""); print $$0 "/bin" }')
LEDGER_PROTO = proto/ledger/v1/ledger.proto
AUTH_PROTO = proto/auth/v1/auth.proto
GATEWAY_LEDGER_PACKAGE = 'Mledger/v1/ledger.proto=gateway/ledger/v1;ledgerv1'
GATEWAY_AUTH_PACKAGE = 'Mauth/v1/auth.proto=gateway/auth/v1;authv1'

.PHONY: build test cover migrate-up migrate-down migrate-auth-up compose-up compose-down logs proto proto-ledger proto-auth

build:
	mkdir -p bin
	go -C hw2/auth build -o ../../bin/auth .
	go -C hw2/ledger build -o ../../bin/ledger .
	go -C hw2/gateway build -o ../../bin/gateway .

test:
	go -C hw2/auth test ./...
	go -C hw2/ledger test ./...
	go -C hw2/gateway test ./...

cover:
	go -C hw2/auth test -race -coverpkg=./... -coverprofile=cover.out ./...
	go -C hw2/ledger test -race -coverpkg=./... -coverprofile=cover.out ./...
	go -C hw2/gateway test -race -coverpkg=./... -coverprofile=cover.out ./...
	awk 'NR == 1 {print} FNR > 1 {print "./hw2/" $$0}' hw2/auth/cover.out hw2/ledger/cover.out hw2/gateway/cover.out > hw2/cover.out

migrate-up migrate-down:
	@set -e; \
	if [ -z "$$DATABASE_URL" ] && [ -f .env ]; then . ./.env; fi; \
	: "$${DATABASE_URL:?set DATABASE_URL in .env or export it}"; \
	PATH="$$PATH:$(GO_BIN)" goose -dir hw2/ledger/migrations postgres "$$DATABASE_URL" $(@:migrate-%=%)

migrate-auth-up:
	@set -e; \
	if [ -z "$$DATABASE_URL" ] && [ -f .env ]; then . ./.env; fi; \
	: "$${DATABASE_URL:?set DATABASE_URL in .env or export it}"; \
	PATH="$$PATH:$(GO_BIN)" goose -dir hw2/auth/migrations -table goose_auth_version postgres "$$DATABASE_URL" up

compose-up:
	docker compose up --build --wait

compose-down:
	docker compose down

logs:
	docker compose logs -f gateway auth ledger redis

proto: proto-ledger proto-auth

proto-ledger:
	PATH="$$PATH:$(GO_BIN)" protoc -I ./proto \
		--go_out=./hw2/ledger --go_opt=paths=source_relative \
		--go-grpc_out=./hw2/ledger --go-grpc_opt=paths=source_relative \
		$(LEDGER_PROTO)
	PATH="$$PATH:$(GO_BIN)" protoc -I ./proto \
		--go_out=./hw2/gateway --go_opt=paths=source_relative --go_opt=$(GATEWAY_LEDGER_PACKAGE) \
		--go-grpc_out=./hw2/gateway --go-grpc_opt=paths=source_relative --go-grpc_opt=$(GATEWAY_LEDGER_PACKAGE) \
		$(LEDGER_PROTO)

proto-auth:
	PATH="$$PATH:$(GO_BIN)" protoc -I ./proto \
		--go_out=./hw2/auth --go_opt=paths=source_relative \
		--go-grpc_out=./hw2/auth --go-grpc_opt=paths=source_relative \
		$(AUTH_PROTO)
	PATH="$$PATH:$(GO_BIN)" protoc -I ./proto \
		--go_out=./hw2/gateway --go_opt=paths=source_relative --go_opt=$(GATEWAY_AUTH_PACKAGE) \
		--go-grpc_out=./hw2/gateway --go-grpc_opt=paths=source_relative --go-grpc_opt=$(GATEWAY_AUTH_PACKAGE) \
		$(AUTH_PROTO)
