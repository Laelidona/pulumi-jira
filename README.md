# pulumi-jira

A Pulumi provider for managing **Jira Cloud configuration** as code: the setup an admin normally clicks together in the Jira UI.

Written in Go with [pulumi-go-provider](https://github.com/pulumi/pulumi-go-provider) and published with a Python SDK (`pulumi_jira`).

> Not affiliated with or endorsed by Atlassian. Jira is a trademark of Atlassian.

## Resources

Every resource in this table uses documented, non-deprecated Jira Cloud REST API v3 endpoints with full create, read, update and delete. One read is marked experimental by Atlassian: `Group` reads through `/group/bulk`, the only non-deprecated way to read a group by id. Lists read back from Jira keep your declared order when only Jira's ordering differs, and lists that are sets (issue types of a scheme, permission grants, context projects and issue types) do not show a diff when only their order changes.

Removing an optional input clears that field in Jira (an empty description, no category, no release date, no lead…) instead of leaving the old value.

| Resource | API | Notes |
|---|---|---|
| `ProjectCategory` | `/projectCategory` | |
| `Project` | `/project` | Id is the numeric project id. Delete moves the project to the trash unless `enableUndo` is false. `projectTypeKey` and `projectTemplateKey` force replacement, which deletes the old project first. Jira keeps a trashed project's key and name, so a replacement needs `enableUndo: false` already applied; preview fails with that advice otherwise. |
| `Component` | `/component` | `project` takes the project key or id; prefer `project.id`. Moving to another project forces replacement; a key rename or switching between key and id of the same project does not. |
| `ProjectVersion` | `/version` | Delete uses `removeAndSwap` without moving issues. Deleting needs Administer Projects in that project: a Jira administrator, even the project lead, must be in the project's Administrators role. |
| `IssueType` | `/issuetype` | `hierarchyLevel` (0 standard, -1 sub-task) forces replacement. Optional `alternativeIssueTypeId` for delete. |
| `Group` | `/group` | Id is the groupId. No rename in the API: a name change replaces the group. Membership is not managed. |
| `ProjectRole` | `/role` | Role actors are not managed. |
| `Screen` | `/screens` | |
| `ScreenTab` | `/screens/{screenId}/tabs` | Id is `<screenId>/<tabId>`. Tab fields are not managed. |
| `CustomField` | `/field` | `type` forces replacement. Delete moves the field to the trash (kept 60 days). Contexts and options are not managed. |
| `Filter` | `/filter` | Owned by the API token's account. Share permissions are not managed. `favourite` goes through `/filter/{id}/favourite`. Delete fails, keeping the filter, when a board still uses it. |
| `Priority` | `/priority` | Without `avatarId`, Jira's built-in medium icon is sent through `iconUrl`, which Atlassian announced it would retire; if Jira refuses it, the first system priority avatar is used. Delete first removes the priority from priority schemes and waits for both Jira tasks. |
| `ScreenScheme` | `/screenscheme` | `defaultScreenId` plus optional view, edit and create screens. |
| `IssueTypeScheme` | `/issuetypescheme` | `issueTypeIds` is updated by adding and removing types; display order is not managed. |
| `PermissionScheme` | `/permissionscheme` | `permissions` is authoritative: every update replaces all grants. Holders are sent as `value` (ids), as Jira recommends. |
| `CustomFieldContext` | `/field/{fieldId}/context` | Id is `<fieldId>/<contextId>`. `issueTypeIds` updates in place; a `projectIds` change deletes and recreates the context (options and default value are lost). |

### Customer support (Jira Service Management, Forms, Automation)

Only what Atlassian's public APIs can write. Create the service desk itself with `Project` and `projectTypeKey="service_desk"`.

| Resource | API | Notes |
|---|---|---|
| `ServiceDeskOrganization` | `/rest/servicedeskapi/organization` | No rename in the API: a name change replaces it. Members are not managed. |
| `ServiceDeskOrganizationLink` | `/rest/servicedeskapi/servicedesk/{id}/organization` | Gives an organization access to a service desk. Id is `<serviceDeskId>/<organizationId>`. |
| `RequestType` | `/rest/servicedeskapi/servicedesk/{id}/requesttype` | **Create and delete are experimental** in Atlassian's API (sent with `X-ExperimentalApi: opt-in`); delete works on company-managed projects only. No update call, so **any change recreates it** with a new id. A new request type is in no portal group, so customers only see it once an admin adds it to a group in the UI (`groupIds` output). |
| `FormTemplate` | Forms API `/project/{project}/form` | Design and publishing settings as JSON strings. Refresh detects deletion, not edits in the form builder. Id is `<project>/<formId>`. `project` takes the key or id (prefer `project.id`); a key rename does not replace the template. |
| `AutomationRule` | Automation API `/rest/v1/rule` | Rule as a JSON string (export one to start), `enabled` defaults to true. Refresh detects deletion and the enabled state, not builder edits. Delete disables the rule first. **Not verified against a real site:** the Automation API rejects scoped tokens, including service account tokens (`401 scope does not match`, Atlassian JRACLOUD-95867), so it needs a classic API token. Atlassian documents no 404 for a missing rule, so whether refresh and delete detect a rule deleted outside Pulumi is unverified. If the state call fails after the rule is created, the rule stays in the Pulumi state and the next update finishes it. |

Still manual (no public write API): queues, SLAs and calendars, portal name/logo/announcement, request type groups and fields, email channel, approvals, canned responses. For on-call (teams, schedules, escalations) use Atlassian's official `atlassian-operations` Terraform provider.

## Configuration

| Key | Environment fallback | |
|---|---|---|
| `jira:siteUrl` | `JIRA_SITE_URL` | e.g. `https://example.atlassian.net` |
| `jira:email` | `JIRA_EMAIL` | Atlassian account that owns the token |
| `jira:apiToken` | `JIRA_API_TOKEN` | Secret |
| `jira:cloudId` | `JIRA_CLOUD_ID` | For `useApiGateway`, `FormTemplate` and `AutomationRule`. Read from the site's public `/_edge/tenant_info`; a configured value must match it, so a stale id cannot send calls to another site |
| `jira:apiGatewayUrl` | `JIRA_API_GATEWAY_URL` | Atlassian API gateway, default `https://api.atlassian.com` |
| `jira:useApiGateway` | `JIRA_USE_API_GATEWAY=true` | Call Jira through `<gateway>/ex/jira/<cloudId>`. Required for scoped API tokens (service accounts) |

The client retries HTTP 429 and 503, honouring `Retry-After`, follows paginated lists, and waits for Jira's asynchronous tasks.

## Example (Python)

```python
import pulumi_jira as jira

category = jira.ProjectCategory("ops", name="Operations")
project = jira.Project(
    "support",
    key="SUP",
    name="Support",
    project_type_key="software",
    lead_account_id="<account id>",
    category_id=category.id,
)
jira.Component("billing", project=project.id, name="Billing")
```

Customer support desk:

```python
desk = jira.Project("support-desk", key="HELP", name="Help", project_type_key="service_desk",
                    project_template_key="com.atlassian.servicedesk:simplified-external-service-desk",
                    lead_account_id="<account id>")
acme = jira.ServiceDeskOrganization("acme", name="Acme")
jira.ServiceDeskOrganizationLink("acme-help", service_desk_id="<service desk id>", organization_id=acme.id)
jira.RequestType("billing", service_desk_id="<service desk id>", issue_type_id="<issue type id>",
                 name="Billing question", help_text="Invoices, payments and refunds")
```

The service desk id is not the project id: read it from `GET /rest/servicedeskapi/servicedesk`.

## Development

```bash
make lint test      # go vet, gofmt, unit tests against an in-memory Jira fake
make build          # bin/pulumi-resource-jira
make sdk            # regenerate sdk/python (CI fails if it is stale)
```

Tests run against an in-memory fake of the documented endpoints. They have not yet run against a real Jira site.

## Test service account

Acceptance tests run as an Atlassian service account on a separate test site, never on a production site.
Atlassian has no public API to create a service account or its token, so that part is done in Atlassian Administration. The scripts do the rest. They store everything in one Vault KV secret, with the fields `site`, `email`, `cloudId` and `apiToken`. They need a logged-in `vault` CLI.

```bash
export VAULT_ADDR=https://<vault>
export PULUMI_JIRA_VAULT_PATH=<kv-mount>/pulumi-jira-test   # default secret/pulumi-jira-test
scripts/test-account-bootstrap.sh https://<test-site>.atlassian.net
```

The bootstrap script logs in to Vault if needed. It uses `vault login -method=${VAULT_LOGIN_METHOD:-oidc} $VAULT_LOGIN_ARGS`. It then runs the check when the secret already has all four fields, and the setup otherwise.

The setup script:
- refuses protected sites (`velmios.atlassian.net`, plus `PULUMI_JIRA_PROTECTED_SITES`);
- looks up the cloud id;
- prints the admin steps, roles and token scopes;
- reads the token with a hidden prompt and writes it to Vault on stdin, so it never appears on a command line;
- runs the check.

```bash
scripts/test-account-check.sh
```

Read-only (GET calls). It checks that the token is accepted through `api.atlassian.com`, that the account is a Jira administrator and a JSM agent, and that the Forms and Automation APIs answer. It then prints how to export the settings for the provider. Service account tokens are scoped, so run the provider with `JIRA_USE_API_GATEWAY=true`. The Automation API rejects scoped tokens (Atlassian JRACLOUD-95867), so its check warns with a service account and `AutomationRule` has no acceptance test.

Run the real API tests with `make acceptance` once the settings are exported. Organization links and request types need the account to be a Jira Service Management agent. Those two tests are skipped unless `PULUMI_JIRA_TEST_JSM_AGENT=true` is set.

## Releases

Every merge to `main` that has user-facing changes releases automatically (`.github/workflows/release.yml`):

- The version comes from Conventional Commits since the last tag: `feat` gives a minor bump, `!` or `BREAKING CHANGE` a major one, anything else a patch.
- The `[Unreleased]` section of `CHANGELOG.md` becomes the release notes. Commits with no user-facing change (docs, tests, CI only, with an empty `[Unreleased]`) do not release.
- A `build` job without secrets runs the tests and builds every release file first: `make dist` builds `pulumi-resource-jira-vX.Y.Z-<os>-<arch>.tar.gz` for Linux, macOS and Windows (amd64 and arm64), which Pulumi downloads automatically, and the `pulumi_jira` Python wheel. Install the wheel with `pip install <wheel URL from the release page>`.
- A `publish` job then commits the changelog, pushes the `vX.Y.Z` tag with the release bot, and creates the GitHub release with those files. Only this job can use the bot's key (the `release` environment, from `main`), and it runs no Go, pip or downloaded code. A failed build leaves no tag behind.
- Actions are pinned by commit, and the Pulumi CLI used for the SDK is pinned by version and SHA-256 (`.github/release/install_pulumi.sh`).

Contributors only add bullets under `[Unreleased]` and use Conventional Commit messages. Never bump versions or tag by hand.

