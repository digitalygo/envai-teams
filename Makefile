COMPOSE_FILE := compose.yaml
COMPOSE       := docker compose
DC            := docker compose exec
CP            := control-plane
GW            := gateway

# Defaults if not in .env
APP_PORT          ?= 80
GATEWAY_PORT      ?= 8081
EDGE_PORT         ?= 8080
FORWARD_DB_PORT   ?= 5432

.PHONY: help up down restart ps logs
.PHONY: php artisan tinker migrate fresh test pint install
.PHONY: go gateway gateway-logs
.PHONY: build rebuild clean

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'

# --- lifecycle ---

up: ## Start all services (postgres, redis, control-plane, gateway)
	$(COMPOSE) up -d
	@echo "control-plane: http://localhost:$(APP_PORT)  gateway: http://localhost:$(GATEWAY_PORT)  edge: http://localhost:$(EDGE_PORT) (make up-edge)"

up-edge: ## Start with edge proxy (single entrypoint :8080 -> path routing)
	$(COMPOSE) --profile edge up -d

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

php: ## Run php inside control-plane (use ARGS="artisan migrate") — e.g. make php ARGS="--version"
	$(DC) $(CP) php $(ARGS)

artisan: ## Run artisan — e.g. make artisan ARGS="migrate --help"
	$(DC) $(CP) php artisan $(ARGS)

tinker: ## Open tinker
	$(DC) $(CP) php artisan tinker

migrate: ## Run migrations
	$(DC) $(CP) php artisan migrate --no-interaction

fresh: ## Fresh migrate with seed
	$(DC) $(CP) php artisan migrate:fresh --seed --no-interaction

test: ## Run pest tests (control-plane)
	$(DC) $(CP) php artisan test --compact $(ARGS)

pint: ## Run pint formatter
	$(DC) $(CP) ./vendor/bin/pint --dirty $(ARGS)

install: ## First-time setup (cp env, key, migrate, npm)
	cp -n .env.example .env 2>/dev/null || true
	cp -n apps/control-plane/.env.example apps/control-plane/.env 2>/dev/null || true
	$(COMPOSE) up -d pgsql redis
	@echo "waiting for pgsql..."
	@sleep 4
	$(DC) $(CP) composer install --no-interaction
	$(DC) $(CP) php artisan key:generate --no-interaction || true
	$(DC) $(CP) php artisan migrate --no-interaction
	@echo "install done — run: make up"

composer: ## Run composer — e.g. make composer ARGS="require foo/bar"
	$(DC) $(CP) composer $(ARGS)

npm: ## Run npm inside control-plane — e.g. make npm ARGS="install"
	$(DC) $(CP) npm $(ARGS)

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
