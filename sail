#!/bin/sh
# Proxy script for vendor/bin/sail
# Works from any directory by resolving the script's location

# Get the directory where this script is located
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"

# Execute vendor/bin/sail with all arguments passed through
"${SCRIPT_DIR}/vendor/bin/sail" "$@"
