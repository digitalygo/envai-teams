#!/usr/bin/env bash
set -euo pipefail

: "${RUNNER_TEMP:?RUNNER_TEMP is required}"
: "${GITHUB_PATH:?GITHUB_PATH is required}"
[[ "$(uname -s):$(uname -m)" == "Linux:x86_64" ]]
root="$(mktemp -d "$RUNNER_TEMP/envai-release-trivy.XXXXXXXX")"
archive="$root/trivy.tar.gz"
curl --fail --silent --show-error --location --proto '=https' --tlsv1.2 \
  'https://github.com/aquasecurity/trivy/releases/download/v0.75.0/trivy_0.75.0_Linux-64bit.tar.gz' \
  --output "$archive"
printf '%s  %s\n' 'c6e65abddb348e25f10549df887045629cf28cc72453cd1c63acb717316b3f3f' "$archive" | sha256sum --check
tar --extract --gzip --file "$archive" --directory "$root" --no-same-owner --no-same-permissions trivy
rm "$archive"
test -x "$root/trivy"
"$root/trivy" --version | grep -Fx 'Version: 0.75.0'
printf '%s\n' "$root" >> "$GITHUB_PATH"
