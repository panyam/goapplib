// Package devstack holds the local stacks every goapplib app on a machine shares, so each app
// doesn't start its own copy of the same infrastructure. Each stack is a shell script and a Makefile
// include under its own directory: lgtm runs one Grafana stack and loads each app's dashboards into
// a folder of its own.
package devstack
