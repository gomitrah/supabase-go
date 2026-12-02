#!/usr/bin/env bash
# Run ./scripts/check-all-except-integration-tests.sh and then
# ./scripts/integration-test.sh, from the repository root, stopping at the
# first that fails. Needs what each of those two needs - see DEVELOPMENT.md.
#
# One check runs separately: ./scripts/comment-check.sh probes live websites -
# see DEVELOPMENT.md for when to run it.
set -euo pipefail

source "$(dirname "$0")/common.sh"
print_start_and_finish_times

./scripts/check-all-except-integration-tests.sh
./scripts/integration-test.sh

echo "✅ All Checks Passed."
