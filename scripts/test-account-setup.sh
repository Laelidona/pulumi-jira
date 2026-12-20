#!/usr/bin/env bash
# Set up the service account pulumi-jira's acceptance tests run as, on a TEST Jira site.
#
# Atlassian has no public API to create a service account or its API token
# (only Atlassian Administration can), so this script:
#   1. checks the site is not production and looks up its cloud id,
#   2. prints the exact admin steps and token scopes, and opens the admin page,
#   3. stores the token and the site settings in one Vault KV secret (the token
#      is read with a hidden prompt and sent to vault on stdin: never on argv,
#      in shell history or on screen),
#   4. runs scripts/test-account-check.sh.
#
# Needs a logged-in vault CLI (VAULT_ADDR set, write access to the path).
# Usage: PULUMI_JIRA_VAULT_PATH=<kv-mount>/<name> scripts/test-account-setup.sh https://<test-site>.atlassian.net
set -euo pipefail

VAULT_PATH="${PULUMI_JIRA_VAULT_PATH:-secret/pulumi-jira-test}"
# Sites the tests must never touch. Extend with PULUMI_JIRA_PROTECTED_SITES (space-separated hosts).
PROTECTED_SITES="velmios.atlassian.net ${PULUMI_JIRA_PROTECTED_SITES:-}"
HERE="$(cd "$(dirname "$0")" && pwd)"

die() { echo "error: $*" >&2; exit 1; }

command -v vault >/dev/null || die "the vault CLI is required"
[[ -n "${VAULT_ADDR:-}" ]] || die "set VAULT_ADDR"
vault token lookup >/dev/null 2>&1 || die "vault is not logged in (vault login)"

site="${1:-}"
[[ -n "$site" ]] || read -r -p "Test site URL (https://<name>.atlassian.net): " site
site="${site%/}"
[[ "$site" =~ ^https://[a-z0-9-]+\.atlassian\.net$ ]] || die "site must look like https://<name>.atlassian.net, got: $site"
host="${site#https://}"
for p in $PROTECTED_SITES; do
  [[ "$host" == "$p" ]] && die "$host is a protected (production) site. Use a separate test site."
done

cloud_id="$(curl -fsS "$site/_edge/tenant_info" | python3 -c 'import json,sys; print(json.load(sys.stdin)["cloudId"])')" \
  || die "could not read $site/_edge/tenant_info"
echo "Site:     $site"
echo "Cloud id: $cloud_id"
echo

cat <<STEPS
Do these steps in Atlassian Administration (an organization admin must do them):

 1. Directory > Service accounts > Create a service account
      Name: pulumi-jira-test
      App access, on $host ONLY:
        - Jira: Administrator (Jira admin)  -> needed for schemes, fields, priorities, ...
        - Jira Service Management: Agent    -> needed for organizations and request types
 2. Open the new account > Create credentials > API token
      Name: pulumi-jira-acceptance    Expiry: 90 days or less
      Scopes (classic):
        manage:jira-configuration   manage:jira-project
        read:jira-work              write:jira-work
        read:jira-user
        manage:servicedesk-customer read:servicedesk-request
      Scopes (granular, only RequestType create has no classic scope):
        read:requesttype:jira-service-management
        write:requesttype:jira-service-management
      Copy the token: Atlassian shows it once.
 3. On $site, give the account the Administrators role on the service desk
    project the tests use (Project settings > People), so it can run automation.

Notes:
 - Scoped tokens only work through api.atlassian.com, so the provider must run
   with JIRA_USE_API_GATEWAY=true (jira:useApiGateway).
 - The Automation API documents no scopes; the check below tells you whether
   this token can call it.
STEPS
echo

if [[ "$(uname)" == "Darwin" ]]; then
  read -r -p "Open admin.atlassian.com now? [y/N] " ans
  if [[ "$ans" =~ ^[Yy]$ ]]; then open "https://admin.atlassian.com"; fi
fi

read -r -p "Press Enter once the service account and token exist..." _
read -r -p "Service account email (ends with @serviceaccount.atlassian.com): " email
[[ "$email" == *@* ]] || die "not an email: $email"

read -r -s -p "API token (hidden): " token; echo
[[ -n "$token" ]] || die "empty token"

# kv put reads a value of "-" from stdin, so the token stays off the command line.
printf '%s' "$token" | vault kv put "$VAULT_PATH" \
  site="$site" email="$email" cloudId="$cloud_id" apiToken=- >/dev/null
unset token
echo "Stored in Vault at $VAULT_PATH (fields site, email, cloudId, apiToken)."
echo

exec "$HERE/test-account-check.sh"
