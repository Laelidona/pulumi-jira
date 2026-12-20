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
	"slices"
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
	protected := append(protectedSites, strings.Fields(os.Getenv("PULUMI_JIRA_PROTECTED_SITES"))...)
	for _, s := range protected {
		if strings.Contains(site, s) {
			t.Fatalf("%s is a protected site", site)
		}
	}
	// With the API gateway, calls go to the cloud id and never to the site URL, so
	// check the cloud id too: it must be this site's, and no protected site's.
	ctx := context.Background()
	probe := jira.New(site, "", "", "pulumi-jira-acceptance")
	siteID, err := probe.CloudID(ctx)
	require.NoError(t, err, "resolve the cloud id of %s", site)
	if id := os.Getenv("JIRA_CLOUD_ID"); id != "" {
		require.Equal(t, siteID, id, "JIRA_CLOUD_ID is not the cloud id of %s", site)
	}
	for _, s := range protected {
		protectedID, err := probe.SiteCloudID(ctx, "https://"+s)
		require.NoError(t, err, "resolve the cloud id of protected site %s", s)
		require.NotEqual(t, protectedID, siteID, "%s has the cloud id of protected site %s", site, s)
	}
	prov, err := New()
	require.NoError(t, err)
	server, err := integration.NewServer(context.Background(), Name, semver.MustParse("0.0.1"), integration.WithProvider(prov))
	require.NoError(t, err)
	require.NoError(t, server.Configure(p.ConfigureRequest{Args: property.Map{}})) // everything from JIRA_* env

	// A plain client with the same routing, for lookups and assertions.
	c := jira.New(site, email, tok, "pulumi-jira-acceptance")
	if os.Getenv("JIRA_USE_API_GATEWAY") == "true" {
		c.BaseURL = "https://api.atlassian.com/ex/jira/" + siteID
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
				// Removing the optional inputs again clears them in Jira.
				up = update(t, server, tc.resource, res, tc.create)
				res.Properties = up.Properties
				requireCleared(t, server, tc.resource, res.ID, tc.update, tc.create)
			}
		})
	}

	t.Run("FilterFavourite", func(t *testing.T) {
		inputs := map[string]any{"name": "pj-fav-" + s, "jql": "statusCategory != Done", "favourite": true}
		res := create(t, server, "Filter", inputs)
		t.Cleanup(func() { destroy(t, server, "Filter", res) })
		assert.True(t, read(t, server, "Filter", res.ID, property.Map{}).Inputs.Get("favourite").AsBool(), "favourite at create")
		inputs["favourite"] = false
		up := update(t, server, "Filter", res, inputs)
		res.Properties = up.Properties
		v, ok := read(t, server, "Filter", res.ID, property.Map{}).Inputs.GetOk("favourite")
		assert.True(t, !ok || v.IsNull() || !v.AsBool(), "unfavourited")
	})
}

// requireCleared reads the object as an import would (no prior state), so Jira's own
// values show, and checks that the inputs set in withInputs but not in without are gone.
func requireCleared(t *testing.T, server integration.Server, resource, id string, withInputs, without map[string]any) {
	t.Helper()
	got := read(t, server, resource, id, property.Map{})
	require.Equal(t, id, got.ID)
	for k := range withInputs {
		if _, kept := without[k]; kept {
			continue
		}
		v, ok := got.Inputs.GetOk(k)
		assert.Truef(t, !ok || v.IsNull(), "%s %s cleared in Jira, still %v", resource, k, v)
	}
}

// TestAcceptanceProject builds a project and the resources that live in it or
// reference it, then clears their optional inputs.
func TestAcceptanceProject(t *testing.T) {
	server, c := acceptanceServer(t)
	ctx := context.Background()
	s, key := suffix(t), "PJ"+letters(t)
	var me struct {
		AccountID string `json:"accountId"`
	}
	require.NoError(t, c.Do(ctx, http.MethodGet, "/myself", nil, nil, &me))

	category := create(t, server, "ProjectCategory", map[string]any{"name": "pj-cat-" + s})
	t.Cleanup(func() { destroy(t, server, "ProjectCategory", category) })
	projectInputs := map[string]any{
		"key": key, "name": "pulumi-jira " + s, "projectTypeKey": "business",
		"projectTemplateKey": "com.atlassian.jira-core-project-templates:jira-core-simplified-task-tracking",
		"leadAccountId":      me.AccountID, "enableUndo": false,
	}
	project := create(t, server, "Project", projectInputs)
	t.Cleanup(func() { destroy(t, server, "Project", project) })

	// Deleting a version needs Administer Projects in the project, which a Jira
	// administrator, even the project lead, does not get by default: join the
	// project's Administrators role.
	var roles map[string]string
	require.NoError(t, c.Do(ctx, http.MethodGet, "/project/"+project.ID+"/role", nil, nil, &roles))
	adminRole, ok := roles["Administrators"]
	require.True(t, ok, "project roles: %v", roles)
	adminRoleID := adminRole[strings.LastIndex(adminRole, "/")+1:]
	require.NoError(t, c.Do(ctx, http.MethodPost, "/project/"+project.ID+"/role/"+adminRoleID, nil, map[string]any{"user": []string{me.AccountID}}, nil))

	t.Run("ProjectOptionals", func(t *testing.T) {
		withOpts := map[string]any{"description": "d", "url": "https://example.com", "categoryId": category.ID}
		for k, v := range projectInputs {
			withOpts[k] = v
		}
		up := update(t, server, "Project", project, withOpts)
		project.Properties = up.Properties
		got := read(t, server, "Project", project.ID, project.Properties)
		assert.Equal(t, category.ID, got.Inputs.Get("categoryId").AsString())
		up = update(t, server, "Project", project, projectInputs)
		project.Properties = up.Properties
		requireCleared(t, server, "Project", project.ID, withOpts, projectInputs)
	})

	t.Run("Component", func(t *testing.T) {
		with := map[string]any{"project": project.ID, "name": "pj-comp-" + s, "description": "d", "leadAccountId": me.AccountID}
		without := map[string]any{"project": project.ID, "name": "pj-comp-" + s}
		res := create(t, server, "Component", with)
		t.Cleanup(func() { destroy(t, server, "Component", res) })
		got := read(t, server, "Component", res.ID, res.Properties)
		assert.Equal(t, project.ID, got.Inputs.Get("project").AsString(), "keeps the project id form")
		assert.Equal(t, me.AccountID, got.Inputs.Get("leadAccountId").AsString())
		up := update(t, server, "Component", res, without)
		res.Properties = up.Properties
		requireCleared(t, server, "Component", res.ID, with, without)
	})

	t.Run("ProjectVersion", func(t *testing.T) {
		with := map[string]any{"projectId": project.ID, "name": "pj-v-" + s, "description": "d", "startDate": "2027-01-01", "releaseDate": "2027-02-01", "released": true}
		without := map[string]any{"projectId": project.ID, "name": "pj-v-" + s}
		res := create(t, server, "ProjectVersion", with)
		t.Cleanup(func() { destroy(t, server, "ProjectVersion", res) })
		got := read(t, server, "ProjectVersion", res.ID, res.Properties)
		assert.Equal(t, "2027-02-01", got.Inputs.Get("releaseDate").AsString())
		up := update(t, server, "ProjectVersion", res, without)
		res.Properties = up.Properties
		requireCleared(t, server, "ProjectVersion", res.ID, with, without)
	})

	t.Run("Screens", func(t *testing.T) {
		screen := create(t, server, "Screen", map[string]any{"name": "pj-scr-" + s})
		t.Cleanup(func() { destroy(t, server, "Screen", screen) })
		view := create(t, server, "Screen", map[string]any{"name": "pj-scr-view-" + s})
		t.Cleanup(func() { destroy(t, server, "Screen", view) })
		tab := create(t, server, "ScreenTab", map[string]any{"screenId": screen.ID, "name": "Details"})
		up := update(t, server, "ScreenTab", tab, map[string]any{"screenId": screen.ID, "name": "More"})
		assert.Equal(t, "More", read(t, server, "ScreenTab", tab.ID, up.Properties).Inputs.Get("name").AsString())
		destroy(t, server, "ScreenTab", tab)

		with := map[string]any{"name": "pj-ss-" + s, "description": "d", "defaultScreenId": screen.ID, "viewScreenId": view.ID}
		without := map[string]any{"name": "pj-ss-" + s, "defaultScreenId": screen.ID}
		scheme := create(t, server, "ScreenScheme", with)
		t.Cleanup(func() { destroy(t, server, "ScreenScheme", scheme) })
		got := read(t, server, "ScreenScheme", scheme.ID, scheme.Properties)
		assert.Equal(t, view.ID, got.Inputs.Get("viewScreenId").AsString())
		up = update(t, server, "ScreenScheme", scheme, without)
		scheme.Properties = up.Properties
		requireCleared(t, server, "ScreenScheme", scheme.ID, with, without)
	})

	t.Run("IssueTypeScheme", func(t *testing.T) {
		var types []struct {
			ID             string `json:"id"`
			HierarchyLevel int    `json:"hierarchyLevel"`
			Scope          any    `json:"scope"`
		}
		require.NoError(t, c.Do(ctx, http.MethodGet, "/issuetype", nil, nil, &types))
		var ids []string
		for _, it := range types {
			if it.HierarchyLevel == 0 && it.Scope == nil && !slices.Contains(ids, it.ID) {
				ids = append(ids, it.ID)
			}
		}
		require.GreaterOrEqual(t, len(ids), 2)
		with := map[string]any{"name": "pj-its-" + s, "description": "d", "issueTypeIds": ids[:2], "defaultIssueTypeId": ids[0]}
		without := map[string]any{"name": "pj-its-" + s, "issueTypeIds": ids[:2]}
		res := create(t, server, "IssueTypeScheme", with)
		t.Cleanup(func() { destroy(t, server, "IssueTypeScheme", res) })
		got := read(t, server, "IssueTypeScheme", res.ID, res.Properties)
		assert.ElementsMatch(t, ids[:2], strings_(got.Inputs.Get("issueTypeIds")))
		up := update(t, server, "IssueTypeScheme", res, without)
		res.Properties = up.Properties
		requireCleared(t, server, "IssueTypeScheme", res.ID, with, without)
	})

	t.Run("CustomField", func(t *testing.T) {
		with := map[string]any{"name": "pj-cf-" + s, "type": "com.atlassian.jira.plugin.system.customfieldtypes:textfield",
			"searcherKey": "com.atlassian.jira.plugin.system.customfieldtypes:textsearcher", "description": "d"}
		without := map[string]any{"name": "pj-cf-" + s, "type": "com.atlassian.jira.plugin.system.customfieldtypes:textfield"}
		field := create(t, server, "CustomField", with)
		t.Cleanup(func() { destroy(t, server, "CustomField", field) })
		up := update(t, server, "CustomField", field, without)
		field.Properties = up.Properties
		requireCleared(t, server, "CustomField", field.ID, with, without)

		ctxWith := map[string]any{"fieldId": field.ID, "name": "pj-ctx-" + s, "description": "d", "projectIds": []string{project.ID}}
		ctxWithout := map[string]any{"fieldId": field.ID, "name": "pj-ctx-" + s, "projectIds": []string{project.ID}}
		fieldCtx := create(t, server, "CustomFieldContext", ctxWith)
		t.Cleanup(func() { destroy(t, server, "CustomFieldContext", fieldCtx) })
		got := read(t, server, "CustomFieldContext", fieldCtx.ID, fieldCtx.Properties)
		assert.Equal(t, []string{project.ID}, strings_(got.Inputs.Get("projectIds")))
		up = update(t, server, "CustomFieldContext", fieldCtx, ctxWithout)
		fieldCtx.Properties = up.Properties
		requireCleared(t, server, "CustomFieldContext", fieldCtx.ID, ctxWith, ctxWithout)
	})

	t.Run("PriorityUsedByAnIssue", func(t *testing.T) {
		prio := create(t, server, "Priority", map[string]any{"name": "pj-prio-used-" + s, "statusColor": "#FF5630"})
		var types []struct {
			ID             string `json:"id"`
			HierarchyLevel int    `json:"hierarchyLevel"`
		}
		require.NoError(t, c.Do(ctx, http.MethodGet, "/issuetype/project", url.Values{"projectId": {project.ID}}, nil, &types))
		require.NotEmpty(t, types)
		issueType := types[0].ID
		for _, it := range types {
			if it.HierarchyLevel == 0 {
				issueType = it.ID
				break
			}
		}
		require.NoError(t, c.Do(ctx, http.MethodPost, "/issue", nil, map[string]any{"fields": map[string]any{
			"project": map[string]string{"id": project.ID}, "issuetype": map[string]string{"id": issueType},
			"summary": "uses " + prio.ID, "priority": map[string]string{"id": prio.ID},
		}}, nil))
		// Jira migrates the issue in a task before the priority can go.
		destroy(t, server, "Priority", prio)
		assert.Empty(t, read(t, server, "Priority", prio.ID, prio.Properties).ID, "deleted")
	})

	t.Run("ProjectReplaceDeletesFirst", func(t *testing.T) {
		urn := presource.NewURN("test", "provider", "", token("Project"), "Project")
		changed := map[string]any{}
		for k, v := range projectInputs {
			changed[k] = v
		}
		changed["projectTypeKey"] = "software"
		delete(changed, "projectTemplateKey")
		check, err := server.Check(p.CheckRequest{Urn: urn, State: project.Properties, Inputs: props(changed)})
		require.NoError(t, err)
		d, err := server.Diff(p.DiffRequest{ID: project.ID, Urn: urn, State: project.Properties, Inputs: check.Inputs})
		require.NoError(t, err)
		assert.True(t, d.DeleteBeforeReplace)
	})

	// Last: renames the project key.
	t.Run("KeyRenameKeepsComponents", func(t *testing.T) {
		comp := create(t, server, "Component", map[string]any{"project": key, "name": "pj-comp-key-" + s})
		t.Cleanup(func() { destroy(t, server, "Component", comp) })
		renamed := map[string]any{}
		for k, v := range projectInputs {
			renamed[k] = v
		}
		renamed["key"] = key + "Z"
		up := update(t, server, "Project", project, renamed)
		project.Properties = up.Properties

		urn := presource.NewURN("test", "provider", "", token("Component"), "Component")
		check, err := server.Check(p.CheckRequest{Urn: urn, State: comp.Properties, Inputs: props(map[string]any{"project": key + "Z", "name": "pj-comp-key-" + s})})
		require.NoError(t, err)
		d, err := server.Diff(p.DiffRequest{ID: comp.ID, Urn: urn, State: comp.Properties, Inputs: check.Inputs})
		require.NoError(t, err)
		for k, x := range d.DetailedDiff {
			assert.NotEqualf(t, p.UpdateReplace, x.Kind, "%s replaces after a key rename", k)
		}
	})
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
