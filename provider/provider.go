// Package provider implements the Pulumi provider for Jira Cloud configuration.
package provider

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"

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
			infer.Resource(&ServiceDeskOrganization{}),
			infer.Resource(&ServiceDeskOrganizationLink{}),
			infer.Resource(&RequestType{}),
			infer.Resource(&FormTemplate{}),
			infer.Resource(&AutomationRule{}),
		).
		Build()
}

// Config is the provider configuration.
type Config struct {
	SiteURL  *string `pulumi:"siteUrl,optional"`
	Email    *string `pulumi:"email,optional"`
	APIToken *string `pulumi:"apiToken,optional" provider:"secret"`
	// CloudID and APIGatewayURL are only needed by Forms and Automation resources.
	CloudID       *string `pulumi:"cloudId,optional"`
	APIGatewayURL *string `pulumi:"apiGatewayUrl,optional"`
	// UseAPIGateway routes Jira and JSM calls through api.atlassian.com/ex/jira/{cloudId},
	// which scoped API tokens (for example service accounts) require.
	UseAPIGateway *bool `pulumi:"useApiGateway,optional"`

	client *jira.Client
	cloud  *cloudInfo
}

// cloudInfo lazily resolves the site's cloud id, shared by every copy of Config.
type cloudInfo struct {
	mu      sync.Mutex
	id      string
	gateway string
}

// Annotate documents the configuration.
func (c *Config) Annotate(a infer.Annotator) {
	a.Describe(&c.SiteURL, "Jira Cloud site URL, for example https://example.atlassian.net. Falls back to JIRA_SITE_URL.")
	a.Describe(&c.Email, "Atlassian account email that owns the API token. Falls back to JIRA_EMAIL.")
	a.Describe(&c.APIToken, "Atlassian API token. Falls back to JIRA_API_TOKEN.")
	a.Describe(&c.CloudID, "Site cloud id, used by FormTemplate and AutomationRule. Falls back to JIRA_CLOUD_ID, then to the site's /_edge/tenant_info.")
	a.Describe(&c.APIGatewayURL, "Atlassian API gateway, used by the Forms and Automation APIs and by useApiGateway. Defaults to https://api.atlassian.com.")
	a.Describe(&c.UseAPIGateway, "Send Jira and JSM calls through <apiGatewayUrl>/ex/jira/<cloudId> instead of the site URL. Required for scoped API tokens, such as service account tokens. Falls back to JIRA_USE_API_GATEWAY=true.")
}

// Configure builds the REST client.
func (c *Config) Configure(ctx context.Context) error {
	site := valueOrEnv(c.SiteURL, "JIRA_SITE_URL")
	email := valueOrEnv(c.Email, "JIRA_EMAIL")
	token := valueOrEnv(c.APIToken, "JIRA_API_TOKEN")
	if site == "" || email == "" || token == "" {
		return errors.New("jira: siteUrl, email and apiToken are required (config or JIRA_SITE_URL, JIRA_EMAIL, JIRA_API_TOKEN)")
	}
	c.client = jira.New(site, email, token, "pulumi-jira/"+Version)
	gateway := valueOrEnv(c.APIGatewayURL, "JIRA_API_GATEWAY_URL")
	if gateway == "" {
		gateway = "https://api.atlassian.com"
	}
	c.cloud = &cloudInfo{id: valueOrEnv(c.CloudID, "JIRA_CLOUD_ID"), gateway: strings.TrimRight(gateway, "/")}
	if c.UseAPIGateway != nil && *c.UseAPIGateway || os.Getenv("JIRA_USE_API_GATEWAY") == "true" {
		if c.cloud.id == "" {
			// tenant_info is public, so this works before the token is accepted.
			id, err := c.client.CloudID(ctx)
			if err != nil {
				return fmt.Errorf("jira: resolve cloud id for useApiGateway (set jira:cloudId to skip this): %w", err)
			}
			c.cloud.id = id
		}
		c.client.BaseURL = c.cloud.gateway + "/ex/jira/" + url.PathEscape(c.cloud.id)
	}
	return nil
}

func cloudID(ctx context.Context) (string, error) {
	cfg := infer.GetConfig[Config](ctx)
	cfg.cloud.mu.Lock()
	defer cfg.cloud.mu.Unlock()
	if cfg.cloud.id == "" {
		id, err := cfg.client.CloudID(ctx)
		if err != nil {
			return "", fmt.Errorf("resolve cloud id (set jira:cloudId to skip this): %w", err)
		}
		cfg.cloud.id = id
	}
	return cfg.cloud.id, nil
}

// formsBase is the Forms REST API base for this site.
func formsBase(ctx context.Context) (string, error) {
	id, err := cloudID(ctx)
	if err != nil {
		return "", err
	}
	return infer.GetConfig[Config](ctx).cloud.gateway + "/jira/forms/cloud/" + url.PathEscape(id), nil
}

// automationBase is the Automation REST API base on the API gateway, the documented path for API tokens.
func automationBase(ctx context.Context) (string, error) {
	id, err := cloudID(ctx)
	if err != nil {
		return "", err
	}
	return infer.GetConfig[Config](ctx).cloud.gateway + "/automation/public/jira/" + url.PathEscape(id) + "/rest/v1", nil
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
