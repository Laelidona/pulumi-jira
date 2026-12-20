# pulumi-jira

A Pulumi provider for managing **Jira Cloud configuration** as code: the setup an admin normally clicks together in the Jira UI.

Written in Go with [pulumi-go-provider](https://github.com/pulumi/pulumi-go-provider) and published with a Python SDK (`pulumi_jira`).

> Not affiliated with or endorsed by Atlassian. Jira is a trademark of Atlassian.

## Resources

Every resource below uses only documented, non-deprecated, non-experimental Jira Cloud REST API v3 endpoints with full create, read, update and delete. Lists read back from Jira keep your declared order when only Jira's ordering differs.

| Resource | API | Notes |
|---|---|---|
| `ProjectCategory` | `/projectCategory` | |
| `Project` | `/project` | Id is the numeric project id. `projectTypeKey` and `projectTemplateKey` force replacement. Delete moves the project to the trash unless `enableUndo` is false. |
| `Component` | `/component` | `project` (key) forces replacement. |
| `ProjectVersion` | `/version` | Delete uses `removeAndSwap` without moving issues. |
| `IssueType` | `/issuetype` | `hierarchyLevel` (0 standard, -1 sub-task) forces replacement. Optional `alternativeIssueTypeId` for delete. |
| `Group` | `/group` | Id is the groupId. No rename in the API: a name change replaces the group. Membership is not managed. |
| `ProjectRole` | `/role` | Role actors are not managed. |
| `Screen` | `/screens` | |
| `ScreenTab` | `/screens/{screenId}/tabs` | Id is `<screenId>/<tabId>`. Tab fields are not managed. |
| `CustomField` | `/field` | `type` forces replacement. Delete moves the field to the trash (kept 60 days). Contexts and options are not managed. |
| `Filter` | `/filter` | Owned by the API token's account. Share permissions are not managed. |
| `Priority` | `/priority` | Delete runs as a Jira task; the provider polls `/task/{id}` until it completes. |
| `ScreenScheme` | `/screenscheme` | `defaultScreenId` plus optional view, edit and create screens. |
| `IssueTypeScheme` | `/issuetypescheme` | `issueTypeIds` is updated by adding and removing types; display order is not managed. |
| `PermissionScheme` | `/permissionscheme` | `permissions` is authoritative: every update replaces all grants. Holders are sent as `value` (ids), as Jira recommends. |
| `CustomFieldContext` | `/field/{fieldId}/context` | Id is `<fieldId>/<contextId>`. `issueTypeIds` updates in place; a `projectIds` change deletes and recreates the context (options and default value are lost). |

Not covered: Jira Service Management request types, queues, SLAs and portal settings, which Atlassian's public API cannot write. For on-call (teams, schedules, escalations) use Atlassian's official `atlassian-operations` Terraform provider.

## Configuration

| Key | Environment fallback | |
|---|---|---|
| `jira:siteUrl` | `JIRA_SITE_URL` | e.g. `https://example.atlassian.net` |
| `jira:email` | `JIRA_EMAIL` | Atlassian account that owns the token |
| `jira:apiToken` | `JIRA_API_TOKEN` | Secret |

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
jira.Component("billing", project=project.key, name="Billing")
```

## Development

```bash
make lint test      # go vet, gofmt, unit tests against an in-memory Jira fake
make build          # bin/pulumi-resource-jira
make sdk            # regenerate sdk/python (CI fails if it is stale)
```

Tests run against an in-memory fake of the documented endpoints. They have not yet run against a real Jira site.
