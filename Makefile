.PHONY: dev down logs test test-unit test-integration lint build e2e clean

dev:
	docker compose up -d --build

down:
	docker compose down

clean:
	docker compose down -v

logs:
	docker compose logs -f

test-unit:
	cd storage-service && go test -race -v ./...
	cd backend && go test -race -v ./...
	cd frontend && npm run typecheck && npm test

test-integration:
	cd tests/integration && go test -race -v ./...

test: test-unit test-integration

lint:
	cd storage-service && go vet ./... && (command -v golangci-lint >/dev/null && golangci-lint run || true)
	cd backend && go vet ./... && (command -v golangci-lint >/dev/null && golangci-lint run || true)
	cd frontend && npm run typecheck

build:
	cd storage-service && go build -o ../bin/storage-service ./cmd/storage
	cd backend && go build -o ../bin/vaultsync-api ./cmd/api && go build -o ../bin/vaultsync-migrate ./cmd/migrate
	cd frontend && npm run build

e2e:
	bash tests/e2e/verify_stack.sh
