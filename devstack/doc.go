// Package devstack holds the local stacks every goapplib app on a machine shares, so each app
// doesn't start its own copy of the same infrastructure. Each stack is a shell script and a Makefile
// include under its own directory. lgtm runs one Grafana stack and loads each app's dashboards into
// a folder of its own. dbs runs one Postgres and one Redis, and gives each app a database of its
// own in each, seeded from the app's folder.
//
// An app adds the devstack command as a tool, so go mod tidy keeps the module in its go.mod and its
// Makefile can include a stack's .mk from the module's folder:
//
//	go get -tool github.com/panyam/goapplib/devstack/cmd/devstack
//	include $(shell go list -m -f '{{.Dir}}' github.com/panyam/goapplib/devstack)/lgtm/lgtm.mk
//
// go tool devstack <stack> <command> runs a stack's script by hand.
package devstack
