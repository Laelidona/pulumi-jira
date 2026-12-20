#!/usr/bin/env bash
# Read-only check that the pulumi-jira test service account works. Makes GET
# calls only. Reads ~/.config/pulumi-jira/test.env and the Keychain token that
# scripts/test-account-setup.sh stored. Exit code is non-zero if a required
# check fails.
set -euo pipefail

KEYCHAIN_SERVICE="pulumi-jira-test"
ENV_FILE="${XDG_CONFIG_HOME:-$HOME/.config}/pulumi-jira/test.env"
PROTECTED_SITES="velmios.atlassian.net ${PULUMI_JIRA_PROTECTED_SITES:-}"
GATEWAY="${JIRA_API_GATEWAY_URL:-https://api.atlassian.com}"

die() { echo "error: $*" >&2; exit 1; }

[[ -f "$ENV_FILE" ]] || die "$ENV_FILE not found: run scripts/test-account-setup.sh first"
# shellcheck disable=SC1090
source "$ENV_FILE"
host="${JIRA_SITE_URL#https://}"
for p in $PROTECTED_SITES; do
  [[ "$host" == "$p" ]] && die "$host is a protected (production) site; refusing."
done
token="$(security find-generic-password -s "$KEYCHAIN_SERVICE" -a "$JIRA_EMAIL" -w 2>/dev/null)" \
  || die "no Keychain item (service $KEYCHAIN_SERVICE, account $JIRA_EMAIL)"

echo "Site:     $JIRA_SITE_URL"
echo "Cloud id: $JIRA_CLOUD_ID"
echo "Account:  $JIRA_EMAIL"
echo

JIRA="$GATEWAY/ex/jira/$JIRA_CLOUD_ID"
body="$(mktemp)"; trap 'rm -f "$body"' EXIT

# get URL -> prints the HTTP status, body in $body. The credentials go to curl on
# stdin, never on its command line.
get() {
  printf 'user = "%s:%s"\n' "$JIRA_EMAIL" "$token" |
    curl -sS -K - -o "$body" -w '%{http_code}' -H 'Accept: application/json' "$1" || true
}
field() { python3 -c "import json,sys; d=json.load(open('$body')); print($1)" 2>/dev/null || echo "?"; }

fail=0
check() { # name required status detail
  local mark="ok"; [[ "$3" == 200 ]] || { mark="FAIL"; [[ "$2" == required ]] && fail=1 || mark="warn"; }
  printf '%-5s %-34s HTTP %s  %s\n' "$mark" "$1" "$3" "$4"
}

s="$(get "$JIRA/rest/api/3/myself")"
check "token accepted (myself)" required "$s" "$( [[ $s == 200 ]] && field 'd.get("displayName","")+" accountType="+d.get("accountType","")')"

s="$(get "$JIRA/rest/api/3/mypermissions?permissions=ADMINISTER")"
check "Jira administrator" required "$s" "$( [[ $s == 200 ]] && field '"yes" if d["permissions"]["ADMINISTER"]["havePermission"] else "NO: give the account the Jira Administrator role"')"

s="$(get "$JIRA/rest/api/3/priority/search?maxResults=1")"
check "admin read (priorities)" required "$s" ""

s="$(get "$JIRA/rest/servicedeskapi/servicedesk")"
desk=""; [[ "$s" == 200 ]] && desk="$(field '",".join(v["projectKey"]+"#"+v["id"] for v in d["values"]) or "none yet"')"
check "JSM agent (service desks)" required "$s" "$desk"

if [[ "$s" == 200 && "$desk" == *"#"* ]]; then
  key="${desk%%#*}"
  s="$(get "$GATEWAY/jira/forms/cloud/$JIRA_CLOUD_ID/project/$key/form")"
  check "Forms API (project $key)" optional "$s" ""
fi

s="$(get "$GATEWAY/automation/public/jira/$JIRA_CLOUD_ID/rest/v1/rule/summary?limit=1")"
check "Automation API" optional "$s" "$( [[ $s == 200 ]] || echo 'AutomationRule tests need another token type')"

echo
if [[ $fail == 0 ]]; then
  echo "Ready. Run the provider against this site with:"
  echo "  set -a; source $ENV_FILE; set +a"
  echo "  export JIRA_API_TOKEN=\"\$(security find-generic-password -s $KEYCHAIN_SERVICE -a \"\$JIRA_EMAIL\" -w)\""
else
  echo "Not ready: fix the FAIL lines above (roles or token scopes)."
fi
exit $fail
