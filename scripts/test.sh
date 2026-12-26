#!/usr/bin/env bash
set -euo pipefail

coverage_file="${COVERAGE_FILE:-/tmp/gh-insitu-coverage.out}"
GOWORK=off go test -coverprofile="$coverage_file" ./...
GOWORK=off go tool cover -func="$coverage_file"
