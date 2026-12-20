#!/usr/bin/env bash
# One entry point for the test service account: logs in to Vault when needed,
# then runs the check if the Vault secret is already complete, or the setup
# otherwise.
#
# Usage:
#   VAULT_ADDR=https://vault.example.com \
#   PULUMI_JIRA_VAULT_PATH=<kv-mount>/<name> \
#   scripts/test-account-bootstrap.sh [https://<test-site>.atlassian.net]
#
# Login: VAULT_LOGIN_METHOD (default oidc) and VAULT_LOGIN_ARGS (extra
# arguments, for example "role=operator" or "-path=sso") are passed to
# `vault login`. Set VAULT_LOGIN_METHOD=token to paste a token instead.
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
export PULUMI_JIRA_VAULT_PATH="${PULUMI_JIRA_VAULT_PATH:-secret/pulumi-jira-test}"

die() { echo "error: $*" >&2; exit 1; }

command -v vault >/dev/null || die "the vault CLI is required"
[[ -n "${VAULT_ADDR:-}" ]] || read -r -p "Vault address (VAULT_ADDR): " VAULT_ADDR
[[ -n "$VAULT_ADDR" ]] || die "VAULT_ADDR is required"
export VAULT_ADDR

if vault token lookup >/dev/null 2>&1; then
  echo "Vault: already logged in to $VAULT_ADDR"
else
  method="${VAULT_LOGIN_METHOD:-oidc}"
  echo "Vault: logging in to $VAULT_ADDR (method $method)"
  # shellcheck disable=SC2086 # VAULT_LOGIN_ARGS is a list of key=value words
  vault login -no-print -method="$method" ${VAULT_LOGIN_ARGS:-}
  vault token lookup >/dev/null 2>&1 || die "vault login did not produce a usable token"
fi
echo

# Complete secret: check it. Otherwise: run the setup (which ends with the check).
fields="$(vault kv get -format=json "$PULUMI_JIRA_VAULT_PATH" 2>/dev/null |
  python3 -c 'import json,sys; d=json.load(sys.stdin)["data"]["data"]; print(" ".join(k for k in ("site","email","cloudId","apiToken") if d.get(k)))' 2>/dev/null || true)"
if [[ "$fields" == "site email cloudId apiToken" ]]; then
  echo "Found a complete secret at $PULUMI_JIRA_VAULT_PATH: checking it."
  exec "$HERE/test-account-check.sh"
fi
if [[ -n "$fields" ]]; then
  echo "Secret at $PULUMI_JIRA_VAULT_PATH has only: $fields (needs site email cloudId apiToken)."
  echo "The setup rewrites it with all four fields."
fi
exec "$HERE/test-account-setup.sh" "$@"
