.PHONY: generate migrate migrate-down migrate-reset run test test-integration lint docker-build

# Подхватываем безопасные значения, затем локальный .env от tripgoctl.
ENV_LOAD = set -a; [ -f .env.example ] && . ./.env.example; [ -f .env ] && . ./.env; set +a;

generate:
	go generate ./...
	protoc \
		--plugin=protoc-gen-go="$$(go tool -n protoc-gen-go)" \
		--plugin=protoc-gen-go-grpc="$$(go tool -n protoc-gen-go-grpc)" \
		--go_out=internal/generated --go_opt=paths=source_relative \
		--go-grpc_out=internal/generated --go-grpc_opt=paths=source_relative \
		--go_opt=Mpush/v1/push.proto=github.com/kodmiq/TripGo-Avito-/internal/generated/push/v1 \
		--go-grpc_opt=Mpush/v1/push.proto=github.com/kodmiq/TripGo-Avito-/internal/generated/push/v1 \
		-I contracts/proto \
		contracts/proto/trip/v1/trip_service.proto \
		contracts/proto/push/v1/push.proto

migrate:
	$(ENV_LOAD) go tool goose -dir migrations postgres "$$DATABASE_URL" up

migrate-down:
	$(ENV_LOAD) go tool goose -dir migrations postgres "$$DATABASE_URL" down

migrate-reset:
	$(ENV_LOAD) go tool goose -dir migrations postgres "$$DATABASE_URL" down-to 0

run:
	go run ./cmd/service

test:
	go test -race -count=1 -coverprofile=coverage.out -coverpkg=./internal/domain/...,./internal/usecase/... ./...
	go tool cover -func=coverage.out

test-integration:
	go test -race -count=1 -tags=integration ./internal/repository/... ./internal/consumer/...

lint:
	golangci-lint run ./...

docker-build:
	docker build -f deploy/Dockerfile -t trip-service:lab1 .
