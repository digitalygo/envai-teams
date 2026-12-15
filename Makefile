COMPOSE_FILE := compose.yaml
COMPOSE       := docker compose
DC            := docker compose exec
CP            := control-plane
GW            := gateway
GWDEV         := gateway-dev

# Defaults if not in .env
APP_PORT          ?= 80
GATEWAY_PORT      ?= 8081
EDGE_PORT         ?= 8111
CONSOLE_USERNS_MODE ?= $(if $(findstring podman,$(COMPOSE)),keep-id,private)
FORWARD_REVERB_PORT ?= 8082
FORWARD_DB_PORT   ?= 5432

# Run containers as the host uid/gid so bind-mounted source edits, go.sum writes
# and lab SQLite/report artifacts are owned by the developer, not root. Matches
# the Sail convention the control-plane image already expects (its entrypoint
# usermods the sail user to $WWWUSER). Override with `make WWWUSER=1000 ...` or
# an exported WWWUSER/WWWGROUP if needed.
WWWUSER  ?= $(shell id -u)
WWWGROUP ?= $(shell id -g)
export WWWUSER WWWGROUP CONSOLE_USERNS_MODE

.PHONY: help up down restart ps logs
.PHONY: php artisan tinker migrate migrate-fresh fresh test test-edge test-edge-laravel test-debug-ui test-resendbox test-laravel test-php test-go test-go-live test-go-live-compile test-go-live-m7 test-all pint install
.PHONY: go gateway gateway-logs subagent-lab subagent-lab-load
.PHONY: console-prepare console-install console-lint console-formatcheck console-typecheck console-test console-build console-dev console-e2e console-image test-console-make
.PHONY: build rebuild clean

help: ## Show this help
	@grep -E '^[a-zA-Z0-9_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'

# --- lifecycle ---

up: ## Build local images and start all services
	$(COMPOSE) up -d --build
	@echo "control-plane: http://localhost:$(APP_PORT)  gateway: http://localhost:$(GATEWAY_PORT)  edge: http://localhost:$(EDGE_PORT) (make up-edge)"

up-edge: ## Build local images and start with edge proxy (single entrypoint :8080)
	$(COMPOSE) --profile edge up -d --build

down: ## Stop all services
	$(COMPOSE) down

restart: ## Restart all services
	$(COMPOSE) down
	$(COMPOSE) up -d

ps: ## List running services
	$(COMPOSE) ps

logs: ## Tail logs for all services
	$(COMPOSE) logs -f

# --- php / laravel (control-plane) ---

php: ## Run php inside control-plane (use ARGS="--version") — e.g. make php ARGS="--version"
	$(DC) $(CP) php $(ARGS)

artisan: ## Run artisan — e.g. make artisan ARGS="migrate --help"
	$(DC) $(CP) php artisan $(ARGS)

tinker: ## Open tinker
	$(DC) $(CP) php artisan tinker

migrate: ## Run migrations (artisan migrate)
	$(DC) $(CP) php artisan migrate --no-interaction $(ARGS)

migrate-fresh: ## Fresh migrate with seed (artisan migrate:fresh --seed) — drops all tables
	$(DC) $(CP) php artisan migrate:fresh --seed --no-interaction $(ARGS)

fresh: ## Alias for migrate-fresh
	@$(MAKE) migrate-fresh $(if $(ARGS),ARGS="$(ARGS)",)

pint: ## Run pint formatter
	$(DC) $(CP) ./vendor/bin/pint --dirty $(ARGS)

# Single root .env is bind-mounted into control-plane, scheduler and queue-worker;
# key:generate runs only when APP_KEY is empty in .env (stdout suppressed so the
# key is never printed).
install: ## First-time setup (root .env, deps, key, migrate)
	cp -n .env.example .env 2>/dev/null || true
	$(COMPOSE) up -d --build pgsql redis $(CP)
	@echo "waiting for Postgres and the control-plane container..."
	@sleep 4
	$(DC) $(CP) composer install --no-interaction
	@grep -qE '^APP_KEY=.+$$' .env 2>/dev/null || $(DC) $(CP) php artisan key:generate --no-interaction >/dev/null
	$(DC) $(CP) php artisan migrate --no-interaction
	@echo "install done — run: make up or make up-edge"

composer: ## Run composer — e.g. make composer ARGS="require foo/bar"
	$(DC) $(CP) composer $(ARGS)

npm: ## Run npm inside control-plane — e.g. make npm ARGS="install"
	$(DC) $(CP) npm $(ARGS)

# --- tests ---

test-laravel: ## Run Laravel pest tests only
	$(DC) $(CP) php artisan test --compact $(ARGS)

test-php: ## Alias for test-laravel
	@$(MAKE) test-laravel $(if $(ARGS),ARGS="$(ARGS)",)

test-go: ## Run Go tests (execution-plane) in the dev toolchain container
	$(COMPOSE) run --rm $(GWDEV) go test ./... $(ARGS)

test-go-live: ## Run the LIVE Go acceptance suite (real OpenRouter; requires OPENROUTER_API_KEY)
	$(COMPOSE) run --rm -e OPENROUTER_API_KEY -e LAB_LIVE_MAX_REQUESTS -e LAB_LIVE_MAX_COST_USD \
		$(GWDEV) go test -tags live -count=1 -v -timeout 20m ./internal/lab/ $(ARGS)

test-go-live-compile: ## Compile the live suite only (no execution / no network)
	$(COMPOSE) run --rm $(GWDEV) go test -tags live -run '^$$' ./internal/lab/... $(ARGS)

test-go-live-m7: ## Run M7 LIVE integration tests (real VFS + Fly.io Sprites)
	$(COMPOSE) run --rm -e ENVAI_VFS_TEST=1 -e ENVAI_SPRITES_TEST=1 $(GWDEV) \
		go test -count=1 -v -timeout 15m ./internal/fakesystem/ ./internal/sprites/ $(ARGS)

.PHONY: test-go-pg test-protected-ocr-conformance wiki-smoke

test-protected-ocr-conformance: ## Verify protected OCR across both planes on a disposable offline stack
	+COMPOSE="$(COMPOSE)" bash scripts/verification/test-protected-ocr.sh

test-go-pg: ## Opt-in real-PostgreSQL Go suite against a pre-migrated testing database (requires H and an exported TEST_DATABASE_URL)
	H="$(H)" COMPOSE="$(COMPOSE)" GWDEV="$(GWDEV)" bash scripts/verification/test-go-pg.sh

wiki-smoke: ## Opt-in cross-runtime wiki smoke (requires H, FFS_REPO and WIKI_SMOKE_DISPOSABLE_DATABASES=1)
	H="$(H)" FFS_REPO="$(FFS_REPO)" COMPOSE="$(COMPOSE)" GWDEV="$(GWDEV)" bash scripts/wiki-integration/run.sh

test-edge: console-build ## Run edge and console image integration tests
	./infra/edge/edge-integration-test.sh

test-edge-laravel: ## Run isolated Edge + Laravel trusted-proxy integration (requires Docker or Podman)
	COMPOSE="$(COMPOSE)" bash scripts/edge-laravel-integration/run.sh

test-debug-ui: ## Run debug UI Node tests (node --test)
	node --test debug-ui/*.test.mjs

test-resendbox: ## Run ResendBox overlay config tests (node --test, needs podman or docker)
	COMPOSE="$(COMPOSE)" node --test infra/resendbox/resendbox.test.mjs

test: ## Run all tests (Go + Laravel + UI + scenarios + console)
	@echo "==> Go tests"
	@$(MAKE) test-go || (echo "Go tests failed" && exit 1)
	@echo "==> Laravel tests"
	@$(MAKE) test-laravel || (echo "Laravel tests failed" && exit 1)
	@echo "==> debug UI tests"
	@$(MAKE) test-debug-ui || (echo "debug UI tests failed" && exit 1)
	@echo "==> resendbox config tests"
	@$(MAKE) test-resendbox || (echo "ResendBox config tests failed" && exit 1)
	@echo "==> scenario consumer tests"
	@$(MAKE) test-scenario-example || (echo "Scenario consumer tests failed" && exit 1)
	@echo "==> console tests"
	@$(MAKE) console-test || (echo "Console tests failed" && exit 1)

test-all: ## Alias for test (all)
	@$(MAKE) test $(if $(ARGS),ARGS="$(ARGS)",)

# --- go (execution-plane) ---

# The production gateway image has no Go toolchain, so all local go commands run in
# the reusable gateway-dev toolchain container against the bind-mounted source.
go: ## Run go inside dev toolchain — e.g. make go ARGS="version"
	$(COMPOSE) run --rm $(GWDEV) go $(ARGS)

gateway: ## Build and restart gateway only
	$(COMPOSE) up -d --build $(GW)

gateway-logs: ## Tail gateway logs
	$(COMPOSE) logs -f $(GW)

# --- subagent lab (live OpenRouter spike) ---

# Both lab commands run in the gateway-dev toolchain container. The OpenRouter
# API key is forwarded ONLY by name (-e OPENROUTER_API_KEY) so its value is never
# echoed into the compose output or shell history; safe ARGS (flags) and any
# already-exported LAB_* env are passed through verbatim. No secret value is
# ever printed.

subagent-lab: ## Run the real subagent lab HTTP server (live OpenRouter; requires OPENROUTER_API_KEY)
	$(COMPOSE) run --rm -e OPENROUTER_API_KEY -e OPENROUTER_MODEL -e OPENROUTER_BASE_URL \
		-e LAB_BIND_ADDR -e LAB_TEMPERATURE -e LAB_MAX_OUTPUT_TOKENS -e LAB_DATABASE_PATH \
		-e LAB_MAX_PROVIDER_CONCURRENCY -e LAB_MAX_BACKGROUND_TASKS -e LAB_MAX_QUEUED_BACKGROUND_TASKS \
		-e LAB_MAX_PENDING_EVENTS_PER_SESSION -e LAB_MAX_DELEGATIONS_PER_TURN \
		-e LAB_PARENT_TIMEOUT -e LAB_CHILD_TIMEOUT -e LAB_PROVIDER_TIMEOUT \
		-e LAB_LIVE_MAX_REQUESTS -e LAB_LIVE_MAX_COST_USD \
		-e LAB_PROVIDER_ORDER -e LAB_PROVIDER_ALLOW_FALLBACKS \
		$(GWDEV) go run ./cmd/subagent-lab $(ARGS)

subagent-lab-load: ## Run the subagent lab under concurrent load (live OpenRouter; requires OPENROUTER_API_KEY)
	# Example: make subagent-lab-load ARGS="-sessions=1,10,25 -background-ratio=0.5 -max-requests=200 -max-cost-usd=0.5"
	# The OpenRouter key and every LAB_*/OPENROUTER_* knob the load tool honors are
	# forwarded EXPLICITLY by name (a -e LAB_* glob does not expand in compose), so
	# no value is ever echoed and no unrelated env is leaked into the container.
	$(COMPOSE) run --rm -e OPENROUTER_API_KEY -e OPENROUTER_MODEL -e OPENROUTER_BASE_URL \
		-e LAB_TEMPERATURE -e LAB_MAX_OUTPUT_TOKENS -e LAB_DATABASE_PATH \
		-e LAB_MAX_PROVIDER_CONCURRENCY -e LAB_MAX_BACKGROUND_TASKS -e LAB_MAX_QUEUED_BACKGROUND_TASKS \
		-e LAB_MAX_PENDING_EVENTS_PER_SESSION -e LAB_MAX_DELEGATIONS_PER_TURN \
		-e LAB_PARENT_TIMEOUT -e LAB_CHILD_TIMEOUT -e LAB_PROVIDER_TIMEOUT \
		-e LAB_LIVE_MAX_REQUESTS -e LAB_LIVE_MAX_COST_USD \
		-e LAB_PROVIDER_ORDER -e LAB_PROVIDER_ALLOW_FALLBACKS \
		$(GWDEV) go run ./cmd/subagent-lab-load $(ARGS)

# --- build / clean ---

build: ## Build images (control-plane + gateway)
	$(COMPOSE) build

rebuild: ## Rebuild without cache
	$(COMPOSE) build --no-cache

clean: ## Stop and remove volumes (destroys db data)
	$(COMPOSE) down -v

SCENARIO_COMPOSE := $(COMPOSE) --env-file /dev/null -p envai-scenario -f compose.scenario.yaml
FIXTURES ?= ./scenario-fixtures.json

.PHONY: scenario-up scenario-down scenario-reset scenario-logs scenario-export scenario-example test-scenario-example test-scenario-bootstrap

scenario-up: ## Build and start the isolated deterministic scenario stack
	$(SCENARIO_COMPOSE) up -d --build --wait --wait-timeout 180

scenario-down: ## Stop the scenario stack and retain its disposable fixture data
	$(SCENARIO_COMPOSE) down

scenario-reset: ## Remove only scenario containers and disposable volumes
	$(SCENARIO_COMPOSE) down --volumes --remove-orphans

scenario-logs: ## Read isolated scenario stack logs
	$(SCENARIO_COMPOSE) logs --tail=100 $(ARGS)

scenario-export: ## Export the generated fixture manifest to a private local file
	@set -eu; umask 077; temporary=$$(mktemp "$(FIXTURES).XXXXXX"); trap 'rm -f "$$temporary"' EXIT; \
	$(SCENARIO_COMPOSE) exec -T control-plane cat /scenario/fixtures.json > "$$temporary"; \
	ln "$$temporary" "$(FIXTURES)"

scenario-example: ## Run the external client-tool scenario example
	SCENARIO_FIXTURES="$(FIXTURES)" node scripts/scenario-testing/example.mjs $(ARGS)

test-scenario-example: ## Test the external scenario example without a live provider
	node --test --experimental-test-coverage scripts/scenario-testing/example*.test.mjs

test-scenario-bootstrap: ## Test private scenario secret generation
	$(DC) $(CP) php artisan test --compact tests/Unit/ScenarioTestingBootstrapTest.php $(ARGS)

CONSOLE_WORKSPACE ?= $(CURDIR)/apps/console/.container-work-$(WWWUSER)
CONSOLE_NODE_MODULES ?= $(CURDIR)/apps/console/node_modules
export CONSOLE_WORKSPACE CONSOLE_NODE_MODULES
CONSOLE_RUN = $(COMPOSE) --profile console-dev run --build --rm --no-deps console-tooling
CONSOLE_E2E_RUN = $(COMPOSE) --profile console-dev run --build --rm --no-deps console-e2e

console-prepare:
	mkdir -p "$(CONSOLE_WORKSPACE)" "$(CONSOLE_NODE_MODULES)" "$(CONSOLE_WORKSPACE)-bun-cache"

console-install: console-prepare
	$(CONSOLE_RUN) bun install --frozen-lockfile

console-lint: console-prepare
	$(CONSOLE_RUN) bun run lint

console-formatcheck: console-prepare
	$(CONSOLE_RUN) bun run formatcheck

console-typecheck: console-prepare
	$(CONSOLE_RUN) bun run typecheck

console-test: console-install
	$(CONSOLE_RUN) bun run testcoverage

console-build: console-install
	$(CONSOLE_RUN) bun run build
	rm -rf apps/console/out
	mkdir -p apps/console/out
	cp -a "$(CONSOLE_WORKSPACE)/out/." apps/console/out/

console-dev: console-prepare
	$(COMPOSE) --profile console-dev run --build --rm --no-deps -p 127.0.0.1::3000 console-tooling

console-e2e: console-install
	$(CONSOLE_E2E_RUN) bun run e2e -- --output=/tmp/playwright-test-results

console-image:
	$(COMPOSE) build console

test-console-make: ## Test console Makefile defaults and overrides
	bash scripts/verification/test-console-make.sh
