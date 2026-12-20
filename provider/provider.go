// Package provider implements the Pulumi provider for Jira Cloud configuration.
package provider

import (
	"context"
	"errors"
	"os"

	p "github.com/pulumi/pulumi-go-provider"
	"github.com/pulumi/pulumi-go-provider/infer"

	"github.com/Laelidona/pulumi-jira/internal/jira"
)

// Name is the Pulumi package name.
const Name = "jira"

// Version is set at build time with -ldflags.
var Version = "0.0.1-dev"

// New builds the provider.
func New() (p.Provider, error) {
	return infer.NewProviderBuilder().
		WithDisplayName("Jira").
		WithDescription("Manage Jira Cloud configuration (projects, issue types, fields, screens, schemes, roles, filters) as code.").
		WithKeywords("jira", "atlassian", "category/utility", "kind/native").
		WithHomepage("https://github.com/Laelidona/pulumi-jira").
		WithRepository("https://github.com/Laelidona/pulumi-jira").
		WithPublisher("Laelidona").
		WithLicense("MIT").
		WithPluginDownloadURL("github://api.github.com/Laelidona/pulumi-jira").
		WithGoImportPath("github.com/Laelidona/pulumi-jira/sdk/go/jira").
		WithNamespace("laelidona").
		WithLanguageMap(map[string]any{
			"python": map[string]any{"packageName": "pulumi_jira", "respectSchemaVersion": true},
		}).
		WithConfig(infer.Config(&Config{})).
		WithResources(
			infer.Resource(&ProjectCategory{}),
			infer.Resource(&Project{}),
			infer.Resource(&Component{}),
			infer.Resource(&ProjectVersion{}),
			infer.Resource(&IssueType{}),
			infer.Resource(&Group{}),
			infer.Resource(&ProjectRole{}),
			infer.Resource(&Screen{}),
			infer.Resource(&ScreenTab{}),
			infer.Resource(&CustomField{}),
			infer.Resource(&Filter{}),
			infer.Resource(&Priority{}),
			infer.Resource(&ScreenScheme{}),
			infer.Resource(&IssueTypeScheme{}),
			infer.Resource(&PermissionScheme{}),
			infer.Resource(&CustomFieldContext{}),
		).
		Build()
}

// Config is the provider configuration.
type Config struct {
	SiteURL  *string `pulumi:"siteUrl,optional"`
	Email    *string `pulumi:"email,optional"`
	APIToken *string `pulumi:"apiToken,optional" provider:"secret"`

	client *jira.Client
}

// Annotate documents the configuration.
func (c *Config) Annotate(a infer.Annotator) {
	a.Describe(&c.SiteURL, "Jira Cloud site URL, for example https://example.atlassian.net. Falls back to JIRA_SITE_URL.")
	a.Describe(&c.Email, "Atlassian account email that owns the API token. Falls back to JIRA_EMAIL.")
	a.Describe(&c.APIToken, "Atlassian API token. Falls back to JIRA_API_TOKEN.")
}

// Configure builds the REST client.
func (c *Config) Configure(_ context.Context) error {
	site := valueOrEnv(c.SiteURL, "JIRA_SITE_URL")
	email := valueOrEnv(c.Email, "JIRA_EMAIL")
	token := valueOrEnv(c.APIToken, "JIRA_API_TOKEN")
	if site == "" || email == "" || token == "" {
		return errors.New("jira: siteUrl, email and apiToken are required (config or JIRA_SITE_URL, JIRA_EMAIL, JIRA_API_TOKEN)")
	}
	c.client = jira.New(site, email, token, "pulumi-jira/"+Version)
	return nil
}

func valueOrEnv(v *string, env string) string {
	if v != nil && *v != "" {
		return *v
	}
	return os.Getenv(env)
}

func client(ctx context.Context) *jira.Client {
	return infer.GetConfig[Config](ctx).client
}
