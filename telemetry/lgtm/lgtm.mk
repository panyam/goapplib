# make lgtm for an app built on goapplib (#340): starts the shared local Grafana stack if needed,
# and loads the app's dashboards into a folder named after it. Include it from the app's Makefile:
#
#   LGTM_APP = notes
#   LGTM_DASHBOARDS = deploy/grafana
#   include $(shell go list -m -f '{{.Dir}}' github.com/panyam/goapplib/telemetry)/lgtm/lgtm.mk
#
# make lgtm-up, lgtm-down and lgtm-status run the script's other commands.

LGTM_MK_DIR := $(dir $(lastword $(MAKEFILE_LIST)))
LGTM ?= sh $(LGTM_MK_DIR)lgtm

.PHONY: lgtm lgtm-up lgtm-down lgtm-status
lgtm: ## Start the local Grafana stack if needed, and load this app's dashboards into its folder
	@test -n "$(LGTM_APP)" || { echo "lgtm.mk: set LGTM_APP to the app's folder name" >&2; exit 1; }
	@test -n "$(LGTM_DASHBOARDS)" || { echo "lgtm.mk: set LGTM_DASHBOARDS to the dashboards' directory" >&2; exit 1; }
	@$(LGTM) dashboards "$(LGTM_APP)" "$(LGTM_DASHBOARDS)"

lgtm-up: ## Start the local Grafana stack, or do nothing when it's running
	@$(LGTM) up

lgtm-down: ## Stop the local Grafana stack; its data stays in its volume
	@$(LGTM) down

lgtm-status: ## Say whether the local Grafana stack is running, and its URLs
	@$(LGTM) status
