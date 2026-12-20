#!/usr/bin/env bash
# Install a pinned Pulumi CLI from its GitHub release, checked against a pinned
# SHA-256, and put it on the job's PATH. Used by check.yml and release.yml.
set -euo pipefail

version=3.281.0
sha256=8518ab4ea43bc32825b4c618d80657e201258e16c32f98b745b51cf8ef28a8da

: "${RUNNER_TEMP:?}"
: "${GITHUB_PATH:?}"
archive="$RUNNER_TEMP/pulumi-v$version-linux-x64.tar.gz"
curl -fsSL -o "$archive" "https://github.com/pulumi/pulumi/releases/download/v$version/pulumi-v$version-linux-x64.tar.gz"
echo "$sha256  $archive" | sha256sum -c -
tar -xzf "$archive" -C "$RUNNER_TEMP"
echo "$RUNNER_TEMP/pulumi" >> "$GITHUB_PATH"
