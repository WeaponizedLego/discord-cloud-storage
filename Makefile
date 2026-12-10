# One entry point for humans and CI. Run `make help`.
PNPM ?= npx --yes pnpm@11.28.3
COMPOSE_FAKE := docker compose -f compose.yaml -f compose.fake.yaml
GOTOOL := go tool -modfile=tools/go.mod

.PHONY: help up up-fake down logs gen gen-server gen-web test test-server test-web lint lint-server lint-web check deploy-backend deploy-web

help: ## Show targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-12s %s\n", $$1, $$2}'

up: ## Start against real Discord (needs .env)
	docker compose up --build -d

up-fake: ## Start against the fake Discord (no setup needed)
	$(COMPOSE_FAKE) up --build -d

down: ## Stop everything
	$(COMPOSE_FAKE) down

logs: ## Follow logs
	$(COMPOSE_FAKE) logs -f

gen: gen-server gen-web ## Regenerate code from api/openapi.yaml

gen-server:
	cd server && go generate ./...

gen-web:
	cd web && $(PNPM) run gen

test: test-server test-web ## Run all tests

test-server:
	cd server && go test -race ./...

test-web:
	cd web && $(PNPM) run test

lint: lint-server lint-web ## Lint and typecheck

lint-server:
	cd server && go vet ./... && $(GOTOOL) golangci-lint run ./...

lint-web:
	cd web && $(PNPM) run lint && $(PNPM) run typecheck

check: lint test ## Everything CI runs

deploy-backend: ## Deploy the API to Cloudflare Containers (see deploy/cloudflare)
	cd deploy/cloudflare && $(PNPM) install --frozen-lockfile && $(PNPM) run deploy:backend

deploy-web: ## Build the web app and deploy it to Cloudflare Pages
	cd web && $(PNPM) install --frozen-lockfile && $(PNPM) run build
	cd deploy/cloudflare && $(PNPM) install --frozen-lockfile && $(PNPM) run deploy:pages
