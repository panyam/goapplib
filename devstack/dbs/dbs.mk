# make dbs for an app on this machine (#375): one shared Postgres and Redis, with a database of the
# app's own in each, seeded from its folder. Include it from the app's Makefile:
#
#   DBS_APP = notes
#   DBS_SEEDS = deploy/dbs
#   DBS_MIGRATE = go run ./cmd/notes migrate
#   include $(shell go list -m -f '{{.Dir}}' github.com/panyam/goapplib/devstack)/dbs/dbs.mk
#
# DBS_NO_PASSWORD=1 leaves the password out of the URL, for an app that reads it from PGPASSWORD;
# $(DBS) password prints it.
#
# DBS_SEEDS holds *.sql seeds for Postgres and *.redis seeds for Redis. DBS_MIGRATE runs after the
# Postgres seeds, with DATABASE_URL set, so a command naming it writes $$DATABASE_URL. Both may be
# empty. A target that runs the app takes the URL
# from the script, which prints it alone on stdout:
#
#   DATABASE_URL = $(shell $(DBS) db $(DBS_APP) $(DBS_SEEDS))

DBS_MK_DIR := $(dir $(lastword $(MAKEFILE_LIST)))
DBS ?= sh $(DBS_MK_DIR)dbs
DBS_SEEDS ?=
DBS_MIGRATE ?=
DBS_NO_PASSWORD ?=

.PHONY: dbs dbs-redis dbs-reset dbs-psql dbs-up dbs-down dbs-status
dbs: ## Make this app's Postgres database if needed, seed it, and print its URL
	@test -n "$(DBS_APP)" || { echo "dbs.mk: set DBS_APP to the app's database name" >&2; exit 1; }
	@DBS_MIGRATE='$(DBS_MIGRATE)' $(DBS) db $(if $(DBS_NO_PASSWORD),--no-password) "$(DBS_APP)" $(DBS_SEEDS)

dbs-redis: ## Give this app a Redis database number of its own, seed it, and print its URL
	@test -n "$(DBS_APP)" || { echo "dbs.mk: set DBS_APP to the app's database name" >&2; exit 1; }
	@$(DBS) redis "$(DBS_APP)" $(DBS_SEEDS)

dbs-reset: ## Empty this app's Postgres and Redis databases, then seed them again
	@test -n "$(DBS_APP)" || { echo "dbs.mk: set DBS_APP to the app's database name" >&2; exit 1; }
	@DBS_MIGRATE='$(DBS_MIGRATE)' $(DBS) reset "$(DBS_APP)" $(DBS_SEEDS)

dbs-psql: ## Open psql on this app's Postgres database
	@$(DBS) psql "$(DBS_APP)"

dbs-up: ## Start the shared Postgres and Redis, or do nothing when they're running
	@$(DBS) up

dbs-down: ## Stop the shared Postgres and Redis; their data stays in their volumes
	@$(DBS) down

dbs-status: ## Say whether the shared Postgres and Redis are running, and each app's database
	@$(DBS) status
