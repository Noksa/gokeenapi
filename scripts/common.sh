#!/usr/bin/env bash

set -euo pipefail

PROJECT_DIR="$(dirname "$(dirname "$(realpath "$0")")")"

# shellcheck source=scripts/theme.sh
source "${PROJECT_DIR}/scripts/theme.sh"
trap 'exit 130' SIGINT
trap 'exit 143' SIGTERM
