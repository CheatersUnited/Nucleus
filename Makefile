TEST_CONTAINER := nucleus-test-$(shell echo $$PPID)

.PHONY: build generate test run

build:
	go build -trimpath -ldflags "-s -w" -o dist/nucleus ./cmd/nucleus

generate:
	sqlc generate

run:
	docker compose up --detach --wait
	set -a; . ./.env; set +a; go run ./cmd/nucleus

test:
	@docker run --rm --detach --name $(TEST_CONTAINER) --env POSTGRES_PASSWORD=test --tmpfs /var/lib/postgresql \
		--publish 127.0.0.1::5432 postgres:18-alpine > /dev/null
	@trap 'docker stop --time 1 $(TEST_CONTAINER) > /dev/null' EXIT; \
		until docker exec $(TEST_CONTAINER) pg_isready --quiet --host 127.0.0.1; do sleep 0.2; done; \
		port=$$(docker port $(TEST_CONTAINER) 5432 | cut -d: -f2); \
		TEST_DATABASE_URL="postgres://postgres:test@127.0.0.1:$$port/postgres" go test -race ./...
