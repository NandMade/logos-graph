SURREAL ?= http://localhost:8000
NS ?= logos
DB ?= curriculum

.PHONY: run dev validate test test-integration vet db schema seed build

run:            ## serve with in-memory store, curriculum from TOML
	go run ./cmd/logos serve

dev:            ## same, with the local dev login (no Auth0 needed)
	LOGOS_DEV_LOGIN=1 go run ./cmd/logos serve

validate:       ## check every TOML node against the pedagogy rules
	go run ./cmd/logos validate curriculum

test:
	go test ./tests/...

test-integration: ## needs `make db schema`
	LOGOS_TEST_SURREAL_URL=$(SURREAL) go test -tags integration -count=1 ./tests/...

vet:
	go vet ./... && go vet -tags integration ./...

db:             ## start SurrealDB locally
	docker compose up -d surrealdb

schema:         ## apply db/schema.surql
	curl -sf -X POST -u root:root -H "Surreal-NS: $(NS)" -H "Surreal-DB: $(DB)" \
	  -H "Accept: application/json" --data-binary @db/schema.surql $(SURREAL)/sql > /dev/null && echo "schema applied"

seed:           ## validate, then load TOML into SurrealDB
	LOGOS_STORE=surreal SURREAL_URL=$(SURREAL) SURREAL_USER=root SURREAL_PASS=root go run ./cmd/logos seed curriculum

build:
	CGO_ENABLED=0 go build -o bin/logos ./cmd/logos
