COMPOSE_FILE := compose.yaml
COMPOSE       := docker compose
DC            := docker compose exec
CP            := control-plane
GW            := gateway

# Defaults if not in .env
APP_PORT          ?= 80
GATEWAY_PORT      ?= 8081
EDGE_PORT         ?= 8080
FORWARD_REVERB_PORT ?= 8082
FORWARD_DB_PORT   ?= 5432

.PHONY: help up down restart ps logs
.PHONY: php artisan tinker migrate migrate-fresh fresh test test-laravel test-php test-go test-all pint install
.PHONY: go gateway gateway-logs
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

install: ## First-time setup (env, control-plane deps, key, migrate)
	cp -n .env.example .env 2>/dev/null || true
	cp -n apps/control-plane/.env.example apps/control-plane/.env 2>/dev/null || true
	$(COMPOSE) up -d --build pgsql redis $(CP)
	@echo "waiting for Postgres and the control-plane container..."
	@sleep 4
	$(DC) $(CP) composer install --no-interaction
	$(DC) $(CP) php artisan key:generate --no-interaction || true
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

test-go: ## Run Go tests (execution-plane) — runs inside gateway container
	$(DC) $(GW) go test ./... $(ARGS)

test: ## Run all tests (Go + Laravel)
	@echo "==> Go tests"
	@$(MAKE) test-go || (echo "Go tests failed" && exit 1)
	@echo "==> Laravel tests"
	@$(MAKE) test-laravel || (echo "Laravel tests failed" && exit 1)

test-all: ## Alias for test (all)
	@$(MAKE) test $(if $(ARGS),ARGS="$(ARGS)",)

# --- go (execution-plane) ---

go: ## Run go inside gateway — e.g. make go ARGS="version"
	$(DC) $(GW) go $(ARGS)

gateway: ## Build and restart gateway only
	$(COMPOSE) up -d --build $(GW)

gateway-logs: ## Tail gateway logs
	$(COMPOSE) logs -f $(GW)

# --- build / clean ---

build: ## Build images (control-plane + gateway)
	$(COMPOSE) build

rebuild: ## Rebuild without cache
	$(COMPOSE) build --no-cache

clean: ## Stop and remove volumes (destroys db data)
	$(COMPOSE) down -v
