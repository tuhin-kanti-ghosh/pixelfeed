DOCKER ?= docker
COMPOSE ?= $(DOCKER) compose

.PHONY: db test-db migrate run test test-integration lint build docker smoke

db:
	$(COMPOSE) -f compose.dev.yaml up -d db

test-db:
	@$(COMPOSE) -f compose.dev.yaml exec -T db createdb -U pixelfeed pixelfeed_test || true

migrate:
	set -a && . ./.env && set +a && go run ./cmd/pixelfeed migrate up

run:
	set -a && . ./.env && set +a && go run ./cmd/pixelfeed serve

test:
	go test ./...

test-integration:
	set -a && . ./.env && set +a && go test -p 1 ./...

lint:
	test -z "$$(gofmt -l .)" && go vet ./...

build:
	go build -o bin/pixelfeed ./cmd/pixelfeed

docker:
	$(DOCKER) build -t pixelfeed:local .

smoke:
	bash scripts/smoke.sh $${BASE_URL:-http://localhost:8080}
