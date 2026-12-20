# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.1] - 2026-12-20

### Fixed

- `pulumi preview` no longer fails when an input comes from a resource not created yet (for example `ScreenScheme.defaultScreenId=screen.id`, `ProjectVersion.projectId`, `ServiceDeskOrganizationLink.organizationId`, `FormTemplate.design`, `AutomationRule.rule`) (TEST-1128).
- Removing an optional input now clears it in Jira. Before, Jira kept the old value and every `pulumi up` showed the same diff again. This affects descriptions, `Project.url` and `categoryId`, `Component.leadAccountId`, `ProjectVersion` dates and flags, `CustomField.searcherKey`, `IssueTypeScheme.defaultIssueTypeId`, `Filter.favourite` and the view, edit and create screens of `ScreenScheme` (TEST-1128).
- `Filter` delete no longer reports success for a filter a board still uses, and refresh only drops a filter that Jira reports as not found. `favourite` changes now reach Jira (TEST-1128).
- `ProjectRole` updates always send a description, which Jira requires (TEST-1128).
- `Priority` delete waits for the priority scheme update task before deleting, and falls back to a system avatar if Jira refuses the default icon URL (TEST-1128).
- Waiting for a Jira task stops after 30 minutes (TEST-1128).
- An `AutomationRule` whose state call fails after creation stays in the Pulumi state instead of being created again (TEST-1128).
- Replacing a `Project` deletes the old one first and is refused at preview unless `enableUndo` is false, since Jira keeps a trashed project's key and name (TEST-1128).
- `Component.project` and `FormTemplate.project` accept the project id, and a project key rename no longer replaces components and form templates (TEST-1128).
- Reordering the issue types of an `IssueTypeScheme` or the grants of a `PermissionScheme` no longer shows a diff (TEST-1128).
- A `Project` whose create answer is lost (timeout) is adopted instead of created twice (TEST-1128).
- A configured `cloudId` must match the site's own cloud id, so a stale id cannot send gateway calls to another site; the acceptance tests and `test-account-check.sh` refuse a production cloud id too (TEST-1128).

### Security

- The release workflow builds and tests in a job without secrets; only the publish job holds the release bot key and it runs no third-party code. Archives and the wheel are built before the tag is pushed. Actions are pinned by commit and the Pulumi CLI by SHA-256 (TEST-1128).

## [0.1.0] - 2026-12-20

### Added

- Provider scaffold on pulumi-go-provider with configuration `siteUrl`, `email` and secret `apiToken` (or `JIRA_SITE_URL`, `JIRA_EMAIL`, `JIRA_API_TOKEN`), and a REST v3 client that retries HTTP 429/503 (TEST-1091).
- Resources `ProjectCategory`, `Project`, `Component`, `ProjectVersion`, `IssueType`, `Group`, `ProjectRole`, `Screen`, `ScreenTab`, `CustomField` and `Filter` (TEST-1091).
- Resources `Priority`, `ScreenScheme`, `IssueTypeScheme`, `PermissionScheme` and `CustomFieldContext`; the client waits for Jira's asynchronous tasks and reads every page of paginated lists (TEST-1091).
- Customer support resources `ServiceDeskOrganization`, `ServiceDeskOrganizationLink`, `RequestType` (experimental Atlassian API, replace-only), `FormTemplate` and `AutomationRule`, with config `cloudId` and `apiGatewayUrl` (TEST-1091).
- Config `useApiGateway` routes Jira and JSM calls through `api.atlassian.com/ex/jira/{cloudId}`, which scoped API tokens such as service account tokens require. Automation calls now use the documented `api.atlassian.com/automation/public/jira/{cloudId}` path (TEST-1091).
- `scripts/test-account-bootstrap.sh` (Vault login, then setup or check), `scripts/test-account-setup.sh` and `scripts/test-account-check.sh` to set up and check the test service account, stored in Vault (TEST-1091).
- `test-account-check.sh` checks the Jira Service Management agent licence (TEST-1091).
- Acceptance tests (`make acceptance`, build tag `acceptance`) against a real test site (TEST-1091).
- `Priority` sends Jira's built-in medium icon when `avatarId` is unset (Jira requires an icon) and, on delete, first removes the priority from the priority schemes that hold it, mapping its issues to each scheme's default (TEST-1091).
- The client always sends `Content-Type: application/json`; JSM answers 415 to bodiless DELETEs without it (TEST-1091).
- Release pipeline: every merge to `main` with user-facing changes cuts a release (version from Conventional Commits, notes from `[Unreleased]`), publishes plugin binaries for Linux, macOS and Windows (amd64 and arm64) under the names Pulumi downloads, and attaches the Python SDK wheel (TEST-1091).
- Generated Python SDK `pulumi_jira` under `sdk/python` and a CI check that it matches the schema (TEST-1091).


[Unreleased]: https://github.com/Laelidona/pulumi-jira/compare/v0.1.1...HEAD
[0.1.1]: https://github.com/Laelidona/pulumi-jira/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/Laelidona/pulumi-jira/compare/v0.0.0...v0.1.0
