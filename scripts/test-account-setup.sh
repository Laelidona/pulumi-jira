#!/usr/bin/env bash
# Set up the service account pulumi-jira's acceptance tests run as, on a TEST Jira site.
#
# Atlassian has no public API to create a service account or its API token
# (only Atlassian Administration can), so this script:
#   1. checks the site is not production and looks up its cloud id,
#   2. prints the exact admin steps and token scopes, and opens the admin page,
#   3. stores the token in the macOS Keychain (the Keychain prompts for it: the
#      token never passes through this script, argv or shell history),
#   4. writes the non-secret settings to ~/.config/pulumi-jira/test.env,
#   5. runs scripts/test-account-check.sh.
#
# Usage: scripts/test-account-setup.sh https://<test-site>.atlassian.net
set -euo pipefail

KEYCHAIN_SERVICE="pulumi-jira-test"
ENV_FILE="${XDG_CONFIG_HOME:-$HOME/.config}/pulumi-jira/test.env"
# Sites the tests must never touch. Extend with PULUMI_JIRA_PROTECTED_SITES (space-separated hosts).
PROTECTED_SITES="velmios.atlassian.net ${PULUMI_JIRA_PROTECTED_SITES:-}"
HERE="$(cd "$(dirname "$0")" && pwd)"

die() { echo "error: $*" >&2; exit 1; }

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
  [[ "$ans" =~ ^[Yy]$ ]] && open "https://admin.atlassian.com"
fi

read -r -p "Press Enter once the service account and token exist..." _
read -r -p "Service account email (ends with @serviceaccount.atlassian.com): " email
[[ "$email" == *@* ]] || die "not an email: $email"

echo
echo "The Keychain now asks for the token: paste it there (input is hidden)."
# -w as the last option makes security(1) prompt for the secret itself.
security add-generic-password -U -s "$KEYCHAIN_SERVICE" -a "$email" -l "pulumi-jira test token ($host)" -w

mkdir -p "$(dirname "$ENV_FILE")"
umask 077
cat > "$ENV_FILE" <<ENV
# pulumi-jira acceptance test settings (no secrets: the token is in the Keychain,
# service "$KEYCHAIN_SERVICE", account "$email").
JIRA_SITE_URL=$site
JIRA_EMAIL=$email
JIRA_CLOUD_ID=$cloud_id
JIRA_USE_API_GATEWAY=true
ENV
echo "Wrote $ENV_FILE"
echo

exec "$HERE/test-account-check.sh"
