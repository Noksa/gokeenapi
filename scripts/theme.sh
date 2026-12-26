#!/usr/bin/env bash

# Shared terminal formatting for Make targets and development scripts.
CYBER_X=$'\033[0m'
CYBER_B=$'\033[1m'
CYBER_D=$'\033[2m'
CYBER_G=$'\033[32m'
CYBER_Y=$'\033[33m'
CYBER_M=$'\033[35m'
CYBER_C=$'\033[36m'
CYBER_W=$'\033[37m'

cyber_step() { printf '%s›%s %s\n' "$CYBER_C" "$CYBER_X" "$*"; }
cyber_log() { printf '  %s\n' "$*"; }
cyber_ok() { printf '%s✓%s %s\n' "$CYBER_G" "$CYBER_X" "$*"; }
cyber_err() { printf 'Error: %s\n' "$*" >&2; }
