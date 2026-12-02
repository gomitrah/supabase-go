#!/usr/bin/env bash
# Run these checks in sequence, from the repository root: build and
# test, telemetry header test, repository-structure check, module-path check,
# workspace-consistency check, release-consistency check, lint, vulnerability
# scan and spell check.
# A convenience for a pre-push sweep that invokes each sibling exactly as CI does
# (./scripts/<name>.sh). CI does NOT call this aggregate - it runs each script as
# its own job so a failure stays clearly attributable to one concern.
#
# Everything here needs only the repository's own toolchains (Go, plus Node
# for the spell check). Two checks run separately:
# ./scripts/integration-test.sh starts a local stack, and
# ./scripts/comment-check.sh probes live websites - see DEVELOPMENT.md for when
# to run each.
set -euo pipefail

source "$(dirname "$0")/common.sh"
print_start_and_finish_times

./scripts/build-and-test.sh
./scripts/telemetry-test.sh
./scripts/check-repository-structure.sh
./scripts/check-module-paths.sh
./scripts/check-workspace-consistency.sh
./scripts/check-release-consistency.sh
./scripts/lint.sh
./scripts/vulncheck.sh
./scripts/spell-check.sh

echo "✅ All Checks Except Integration Tests Passed."
