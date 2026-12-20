#!/usr/bin/env bash
# Read-only check that the pulumi-jira test service account works. Makes GET
# calls only. Reads the Vault secret scripts/test-account-setup.sh wrote.
# Exit code is non-zero if a required check fails.
#
# Usage: PULUMI_JIRA_VAULT_PATH=<kv-mount>/<name> scripts/test-account-check.sh
set -euo pipefail

VAULT_PATH="${PULUMI_JIRA_VAULT_PATH:-secret/pulumi-jira-test}"
PROTECTED_SITES="velmios.atlassian.net ${PULUMI_JIRA_PROTECTED_SITES:-}"
GATEWAY="${JIRA_API_GATEWAY_URL:-https://api.atlassian.com}"

die() { echo "error: $*" >&2; exit 1; }

command -v vault >/dev/null || die "the vault CLI is required"
secret="$(vault kv get -format=json "$VAULT_PATH" 2>/dev/null)" || die "cannot read $VAULT_PATH from Vault (VAULT_ADDR set? logged in?)"
kv() { python3 -c 'import json,sys; print(json.load(sys.stdin)["data"]["data"][sys.argv[1]])' "$1" <<<"$secret"; }
JIRA_SITE_URL="$(kv site)"; JIRA_EMAIL="$(kv email)"; JIRA_CLOUD_ID="$(kv cloudId)"; token="$(kv apiToken)"
unset secret
host="${JIRA_SITE_URL#https://}"
for p in $PROTECTED_SITES; do
  [[ "$host" == "$p" ]] && die "$host is a protected (production) site; refusing."
done

# Calls below go to the cloud id through the gateway, never to the site URL: the
# cloud id must be this site's and no protected site's.
tenant_id() { curl -fsS "https://${1#https://}/_edge/tenant_info" | python3 -c 'import json,sys; print(json.load(sys.stdin)["cloudId"])'; }
site_id="$(tenant_id "$host")" || die "cannot resolve the cloud id of $host"
[[ "$site_id" == "$JIRA_CLOUD_ID" ]] || die "cloudId $JIRA_CLOUD_ID in $VAULT_PATH is not the cloud id of $host ($site_id)"
for p in $PROTECTED_SITES; do
  protected_id="$(tenant_id "$p")" || die "cannot resolve the cloud id of protected site $p"
  [[ "$protected_id" != "$site_id" ]] || die "$host has the cloud id of protected site $p; refusing."
done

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

s="$(get "$JIRA/rest/api/3/myself?expand=applicationRoles")"
roles=""; [[ "$s" == 200 ]] && roles="$(field '" ".join(r["key"] for r in d.get("applicationRoles",{}).get("items",[]))')"
[[ " $roles " == *" jira-servicedesk "* ]] || s="no role"
check "JSM agent licence (jira-servicedesk)" optional "$s" "$( [[ $s == 200 ]] && echo yes || echo "roles: ${roles:-none}; organization links and request types need it")"

s="$(get "$JIRA/rest/api/3/mypermissions?permissions=ADMINISTER")"
check "Jira administrator" required "$s" "$( [[ $s == 200 ]] && field '"yes" if d["permissions"]["ADMINISTER"]["havePermission"] else "NO: give the account the Jira Administrator role"')"

s="$(get "$JIRA/rest/api/3/priority/search?maxResults=1")"
check "admin read (priorities)" required "$s" ""

s="$(get "$JIRA/rest/servicedeskapi/servicedesk")"
desk=""; [[ "$s" == 200 ]] && desk="$(field '",".join(v["projectKey"]+"#"+v["id"] for v in d["values"]) or "none yet"')"
check "JSM API (service desks)" required "$s" "$desk"

if [[ "$s" == 200 && "$desk" == *"#"* ]]; then
  key="${desk%%#*}"
  s="$(get "$GATEWAY/jira/forms/cloud/$JIRA_CLOUD_ID/project/$key/form")"
  check "Forms API (project $key)" optional "$s" "$( [[ $s == 404 ]] && echo "no access to $key; the acceptance tests use their own project")"
fi

s="$(get "$GATEWAY/automation/public/jira/$JIRA_CLOUD_ID/rest/v1/rule/summary?limit=1")"
check "Automation API" optional "$s" "$( [[ $s == 200 ]] || echo 'expected with scoped tokens (Atlassian JRACLOUD-95867)')"

echo
if [[ $fail == 0 ]]; then
  echo "Ready. Run the provider against this site with:"
  echo "  export JIRA_USE_API_GATEWAY=true"
  echo "  for f in site:JIRA_SITE_URL email:JIRA_EMAIL cloudId:JIRA_CLOUD_ID apiToken:JIRA_API_TOKEN; do"
  echo "    export \"\${f#*:}=\$(vault kv get -field=\"\${f%%:*}\" $VAULT_PATH)\"; done"
else
  echo "Not ready: fix the FAIL lines above (roles or token scopes)."
fi
exit $fail
