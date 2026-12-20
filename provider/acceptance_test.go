//go:build acceptance

package provider

// Acceptance tests against a real Jira Cloud TEST site. They create and delete
// real objects, named with a random suffix. Run with:
//
//	JIRA_SITE_URL=… JIRA_EMAIL=… JIRA_API_TOKEN=… JIRA_CLOUD_ID=… JIRA_USE_API_GATEWAY=true \
//	  go test -tags acceptance -run TestAcceptance -v ./provider/
//
// scripts/test-account-check.sh prints how to export these from Vault.
// Organization links and request types need a Jira Service Management agent;
// set PULUMI_JIRA_TEST_JSM_AGENT=true to run them.

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/blang/semver"
	p "github.com/pulumi/pulumi-go-provider"
	"github.com/pulumi/pulumi-go-provider/integration"
	presource "github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Laelidona/pulumi-jira/internal/jira"
)

var protectedSites = []string{"velmios.atlassian.net"}

func acceptanceServer(t *testing.T) (integration.Server, *jira.Client) {
	t.Helper()
	site, email, tok := os.Getenv("JIRA_SITE_URL"), os.Getenv("JIRA_EMAIL"), os.Getenv("JIRA_API_TOKEN")
	if site == "" || email == "" || tok == "" {
		t.Skip("JIRA_SITE_URL, JIRA_EMAIL and JIRA_API_TOKEN are not set")
	}
	for _, s := range append(protectedSites, strings.Fields(os.Getenv("PULUMI_JIRA_PROTECTED_SITES"))...) {
		if strings.Contains(site, s) {
			t.Fatalf("%s is a protected site", site)
		}
	}
	prov, err := New()
	require.NoError(t, err)
	server, err := integration.NewServer(context.Background(), Name, semver.MustParse("0.0.1"), integration.WithProvider(prov))
	require.NoError(t, err)
	require.NoError(t, server.Configure(p.ConfigureRequest{Args: property.Map{}})) // everything from JIRA_* env

	// A plain client with the same routing, for lookups and assertions.
	c := jira.New(site, email, tok, "pulumi-jira-acceptance")
	if os.Getenv("JIRA_USE_API_GATEWAY") == "true" {
		id := os.Getenv("JIRA_CLOUD_ID")
		if id == "" {
			id, err = c.CloudID(context.Background())
			require.NoError(t, err)
		}
		c.BaseURL = "https://api.atlassian.com/ex/jira/" + id
	}
	return server, c
}

func suffix(t *testing.T) string {
	b := make([]byte, 3)
	_, err := rand.Read(b)
	require.NoError(t, err)
	return fmt.Sprintf("%x", b)
}

func letters(t *testing.T) string {
	b := make([]byte, 4)
	_, err := rand.Read(b)
	require.NoError(t, err)
	out := make([]byte, len(b))
	for i, x := range b {
		out[i] = 'A' + x%26
	}
	return string(out)
}

func requireJSMAgent(t *testing.T) {
	t.Helper()
	if os.Getenv("PULUMI_JIRA_TEST_JSM_AGENT") != "true" {
		t.Skip("needs a Jira Service Management agent account: set PULUMI_JIRA_TEST_JSM_AGENT=true")
	}
}

func destroy(t *testing.T, server integration.Server, resource string, res p.CreateResponse) {
	t.Helper()
	urn := presource.NewURN("test", "provider", "", token(resource), resource)
	err := server.Delete(p.DeleteRequest{ID: res.ID, Urn: urn, Properties: res.Properties})
	assert.NoErrorf(t, err, "delete %s %s", resource, res.ID)
}

// TestAcceptancePlatform runs create, update, refresh and delete on the
// platform resources that need nothing else.
func TestAcceptancePlatform(t *testing.T) {
	server, _ := acceptanceServer(t)
	s := suffix(t)
	cases := []struct {
		resource       string
		create, update map[string]any
	}{
		{"ProjectCategory", map[string]any{"name": "pj-cat-" + s}, map[string]any{"name": "pj-cat-" + s, "description": "updated"}},
		{"Priority", map[string]any{"name": "pj-prio-" + s, "statusColor": "#FF5630"}, map[string]any{"name": "pj-prio-" + s, "statusColor": "#DE350B", "description": "updated"}},
		{"Group", map[string]any{"name": "pj-group-" + s}, nil},
		{"ProjectRole", map[string]any{"name": "pj-role-" + s}, map[string]any{"name": "pj-role-" + s, "description": "updated"}},
		{"Screen", map[string]any{"name": "pj-screen-" + s}, map[string]any{"name": "pj-screen-" + s, "description": "updated"}},
		{"Filter", map[string]any{"name": "pj-filter-" + s, "jql": "statusCategory != Done"}, map[string]any{"name": "pj-filter-" + s, "jql": "statusCategory = Done"}},
		{"IssueType", map[string]any{"name": "pj-type-" + s}, map[string]any{"name": "pj-type-" + s, "description": "updated"}},
		{"PermissionScheme",
			map[string]any{"name": "pj-perm-" + s, "permissions": []map[string]any{{"permission": "BROWSE_PROJECTS", "holderType": "anyone"}}},
			map[string]any{"name": "pj-perm-" + s, "permissions": []map[string]any{{"permission": "BROWSE_PROJECTS", "holderType": "anyone"}, {"permission": "CREATE_ISSUES", "holderType": "anyone"}}}},
	}
	for _, tc := range cases {
		t.Run(tc.resource, func(t *testing.T) {
			res := create(t, server, tc.resource, tc.create)
			t.Cleanup(func() { destroy(t, server, tc.resource, res) })
			got := read(t, server, tc.resource, res.ID, res.Properties)
			require.Equal(t, res.ID, got.ID, "readable after create")
			if tc.update != nil {
				up := update(t, server, tc.resource, res, tc.update)
				res.Properties = up.Properties
				got = read(t, server, tc.resource, res.ID, res.Properties)
				for k, v := range tc.update {
					if s, ok := v.(string); ok {
						assert.Equalf(t, s, got.Inputs.Get(k).AsString(), "%s after update", k)
					}
				}
				if tc.resource == "PermissionScheme" {
					assert.Equal(t, 2, got.Inputs.Get("permissions").AsArray().Len())
				}
			}
		})
	}
}

// TestAcceptanceSupport builds a service desk and the customer support resources on it.
func TestAcceptanceSupport(t *testing.T) {
	server, c := acceptanceServer(t)
	ctx := context.Background()
	s, key := suffix(t), "PJ"+letters(t)

	var me struct {
		AccountID string `json:"accountId"`
	}
	require.NoError(t, c.Do(ctx, http.MethodGet, "/myself", nil, nil, &me))

	project := create(t, server, "Project", map[string]any{
		"key": key, "name": "pulumi-jira " + s, "projectTypeKey": "service_desk",
		"projectTemplateKey": "com.atlassian.servicedesk:simplified-external-service-desk",
		"leadAccountId":      me.AccountID, "enableUndo": false,
	})
	t.Cleanup(func() { destroy(t, server, "Project", project) })

	var desks struct {
		Values []struct {
			ID         string `json:"id"`
			ProjectKey string `json:"projectKey"`
		} `json:"values"`
	}
	require.NoError(t, c.Call(ctx, jira.Request{Base: c.BaseURL + "/rest/servicedeskapi", Method: http.MethodGet, Path: "/servicedesk", Query: url.Values{"limit": {"100"}}}, &desks))
	deskID := ""
	for _, d := range desks.Values {
		if d.ProjectKey == key {
			deskID = d.ID
		}
	}
	require.NotEmpty(t, deskID, "service desk for %s", key)

	var perms struct {
		Permissions map[string]struct {
			HavePermission bool `json:"havePermission"`
		} `json:"permissions"`
	}
	require.NoError(t, c.Do(ctx, http.MethodGet, "/mypermissions", url.Values{"projectKey": {key}, "permissions": {"ADMINISTER_PROJECTS,ADMINISTER,SERVICEDESK_AGENT"}}, nil, &perms))
	for k, v := range perms.Permissions {
		t.Logf("permission %s on %s: %v", k, key, v.HavePermission)
	}

	t.Run("Organization", func(t *testing.T) {
		org := create(t, server, "ServiceDeskOrganization", map[string]any{"name": "pj-org-" + s})
		t.Cleanup(func() { destroy(t, server, "ServiceDeskOrganization", org) })
		got := read(t, server, "ServiceDeskOrganization", org.ID, org.Properties)
		assert.Equal(t, "pj-org-"+s, got.Inputs.Get("name").AsString())
	})

	t.Run("OrganizationLink", func(t *testing.T) {
		requireJSMAgent(t)
		org := create(t, server, "ServiceDeskOrganization", map[string]any{"name": "pj-org-link-" + s})
		t.Cleanup(func() { destroy(t, server, "ServiceDeskOrganization", org) })
		link := create(t, server, "ServiceDeskOrganizationLink", map[string]any{"serviceDeskId": deskID, "organizationId": org.ID})
		got := read(t, server, "ServiceDeskOrganizationLink", link.ID, link.Properties)
		assert.Equal(t, link.ID, got.ID, "linked")
		destroy(t, server, "ServiceDeskOrganizationLink", link)
		got = read(t, server, "ServiceDeskOrganizationLink", link.ID, link.Properties)
		assert.Empty(t, got.ID, "unlinked")
	})

	t.Run("RequestType", func(t *testing.T) {
		requireJSMAgent(t)
		var types []struct {
			ID      string `json:"id"`
			Subtask bool   `json:"subtask"`
		}
		require.NoError(t, c.Do(ctx, http.MethodGet, "/issuetype/project", url.Values{"projectId": {project.ID}}, nil, &types))
		issueType := ""
		for _, it := range types {
			if !it.Subtask {
				issueType = it.ID
				break
			}
		}
		require.NotEmpty(t, issueType)
		rt := create(t, server, "RequestType", map[string]any{"serviceDeskId": deskID, "issueTypeId": issueType, "name": "pj-rt-" + s, "helpText": "acceptance"})
		t.Cleanup(func() { destroy(t, server, "RequestType", rt) })
		got := read(t, server, "RequestType", rt.ID, rt.Properties)
		assert.Equal(t, "pj-rt-"+s, got.Inputs.Get("name").AsString())
	})

	t.Run("FormTemplate", func(t *testing.T) {
		design := `{"conditions":{},"layout":[{"version":1,"type":"doc","content":[{"type":"extension","attrs":{"extensionType":"com.thinktilt.proforma","extensionKey":"question","parameters":{"id":1}}}]}],` +
			`"questions":{"1":{"type":"ts","label":"Realm","validation":{"rq":false}}},"sections":{},"settings":{"name":"pj-form-` + s + `","submit":{"lock":false,"pdf":false}}}`
		form := create(t, server, "FormTemplate", map[string]any{"project": key, "design": design})
		t.Cleanup(func() { destroy(t, server, "FormTemplate", form) })
		got := read(t, server, "FormTemplate", form.ID, form.Properties)
		assert.Equal(t, form.ID, got.ID)
	})
}
