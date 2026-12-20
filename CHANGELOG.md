# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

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


[Unreleased]: https://github.com/Laelidona/pulumi-jira/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/Laelidona/pulumi-jira/compare/v0.0.0...v0.1.0
