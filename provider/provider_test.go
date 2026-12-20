package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/blang/semver"
	p "github.com/pulumi/pulumi-go-provider"
	"github.com/pulumi/pulumi-go-provider/integration"
	presource "github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newServer(t *testing.T) (integration.Server, *fakeJira) {
	t.Helper()
	fake, url := newFakeJira(t)
	prov, err := New()
	require.NoError(t, err)
	server, err := integration.NewServer(context.Background(), Name, semver.MustParse("0.0.1"), integration.WithProvider(prov))
	require.NoError(t, err)
	require.NoError(t, server.Configure(p.ConfigureRequest{Args: property.NewMap(map[string]property.Value{
		"siteUrl":       property.New(url),
		"email":         property.New("bot@example.com"),
		"apiToken":      property.New("token"),
		"apiGatewayUrl": property.New(url),
	})}))
	return server, fake
}

func props(m map[string]any) property.Map {
	values := map[string]property.Value{}
	for k, v := range m {
		switch x := v.(type) {
		case string:
			values[k] = property.New(x)
		case bool:
			values[k] = property.New(x)
		case int:
			values[k] = property.New(float64(x))
		case []string:
			items := make([]property.Value, 0, len(x))
			for _, i := range x {
				items = append(items, property.New(i))
			}
			values[k] = property.New(property.NewArray(items))
		case []map[string]any:
			items := make([]property.Value, 0, len(x))
			for _, i := range x {
				items = append(items, property.New(props(i)))
			}
			values[k] = property.New(property.NewArray(items))
		}
	}
	return property.NewMap(values)
}

func token(name string) tokens.Type { return tokens.Type("jira:index:" + name) }

func TestLifecycles(t *testing.T) {
	cases := []struct {
		resource   string
		collection string
		create     map[string]any
		update     map[string]any
	}{
		{"ProjectCategory", "projectCategory", map[string]any{"name": "Ops"}, map[string]any{"name": "Operations", "description": "Run"}},
		{"Project", "project",
			map[string]any{"key": "SUP", "name": "Support", "projectTypeKey": "software", "leadAccountId": "acc-1"},
			map[string]any{"key": "SUP", "name": "Customer support", "projectTypeKey": "software", "leadAccountId": "acc-2", "categoryId": "10001"}},
		{"Component", "component",
			map[string]any{"project": "SUP", "name": "Billing"},
			map[string]any{"project": "SUP", "name": "Billing", "description": "Invoices", "assigneeType": "PROJECT_LEAD"}},
		{"ProjectVersion", "version",
			map[string]any{"projectId": "10000", "name": "v1"},
			map[string]any{"projectId": "10000", "name": "v1", "released": true, "releaseDate": "2027-01-31"}},
		{"IssueType", "issuetype", map[string]any{"name": "Incident"}, map[string]any{"name": "Incident", "description": "Prod issue"}},
		{"Group", "group", map[string]any{"name": "support-agents"}, nil},
		{"ProjectRole", "role", map[string]any{"name": "Agents"}, map[string]any{"name": "Support agents", "description": "Answer tickets"}},
		{"Screen", "screens", map[string]any{"name": "Support screen"}, map[string]any{"name": "Support screen", "description": "Default"}},
		{"CustomField", "field",
			map[string]any{"name": "Realm", "type": "com.atlassian.jira.plugin.system.customfieldtypes:textfield"},
			map[string]any{"name": "Realm id", "type": "com.atlassian.jira.plugin.system.customfieldtypes:textfield", "description": "Velmios realm"}},
		{"Filter", "filter",
			map[string]any{"name": "Open support", "jql": "project = SUP"},
			map[string]any{"name": "Open support", "jql": "project = SUP AND statusCategory != Done", "favourite": true}},
		{"Priority", "priority",
			map[string]any{"name": "Urgent", "statusColor": "#FF5630"},
			map[string]any{"name": "Urgent", "statusColor": "#DE350B", "description": "Customer blocked"}},
		{"ScreenScheme", "screenscheme",
			map[string]any{"name": "Support", "defaultScreenId": "1"},
			map[string]any{"name": "Support screens", "defaultScreenId": "1", "description": "Agents"}},
		{"IssueTypeScheme", "issuetypescheme",
			map[string]any{"name": "Support", "issueTypeIds": []string{"10001"}},
			map[string]any{"name": "Support types", "issueTypeIds": []string{"10001"}, "defaultIssueTypeId": "10001"}},
		{"PermissionScheme", "permissionscheme",
			map[string]any{"name": "Support", "permissions": []map[string]any{{"permission": "BROWSE_PROJECTS", "holderType": "anyone"}}},
			map[string]any{"name": "Support perms", "description": "Agents only", "permissions": []map[string]any{{"permission": "BROWSE_PROJECTS", "holderType": "anyone"}}}},
	}
	for _, tc := range cases {
		t.Run(tc.resource, func(t *testing.T) {
			server, fake := newServer(t)
			test := integration.LifeCycleTest{
				Resource: token(tc.resource),
				Create: integration.Operation{
					Inputs: props(tc.create),
					Hook: func(_, _ property.Map) {
						assert.Equal(t, 1, fake.count(tc.collection), "created in Jira")
					},
				},
			}
			if tc.update != nil {
				test.Updates = []integration.Operation{{
					Inputs: props(tc.update),
					Hook: func(_, _ property.Map) {
						for k, v := range tc.update {
							switch v.(type) {
							case []string, []map[string]any:
								continue // lists have dedicated tests
							}
							if k == "projectId" || k == "categoryId" || k == "type" || k == "project" || k == "projectTypeKey" || k == "defaultScreenId" {
								continue
							}
							found := false
							for _, obj := range fake.objects[tc.collection] {
								if want, ok := v.(int); ok {
									found = obj[k] == float64(want)
								} else {
									found = obj[k] == v
								}
							}
							assert.Truef(t, found, "%s=%v sent on update", k, v)
						}
					},
				}}
			}
			test.Run(t, server)
			assert.Equal(t, 0, fake.count(tc.collection), "deleted from Jira")
		})
	}
}

func TestScreenTabLifecycle(t *testing.T) {
	server, fake := newServer(t)
	urn := presource.NewURN("test", "provider", "", token("Screen"), "s")
	screen, err := server.Create(p.CreateRequest{Urn: urn, Properties: props(map[string]any{"name": "S"})})
	require.NoError(t, err)

	integration.LifeCycleTest{
		Resource: token("ScreenTab"),
		Create: integration.Operation{
			Inputs: props(map[string]any{"screenId": screen.ID, "name": "Details"}),
			Hook: func(_, out property.Map) {
				assert.Len(t, fake.tabs[screen.ID], 1)
				assert.NotEmpty(t, out.Get("tabId").AsString())
			},
		},
		Updates: []integration.Operation{{
			Inputs: props(map[string]any{"screenId": screen.ID, "name": "More"}),
			Hook: func(_, _ property.Map) {
				for _, name := range fake.tabs[screen.ID] {
					assert.Equal(t, "More", name)
				}
			},
		}},
	}.Run(t, server)
	assert.Empty(t, fake.tabs[screen.ID])
}

func TestReadRefreshesDriftAndDetectsDeletion(t *testing.T) {
	server, fake := newServer(t)
	urn := presource.NewURN("test", "provider", "", token("ProjectRole"), "r")
	created, err := server.Create(p.CreateRequest{Urn: urn, Properties: props(map[string]any{"name": "Agents"})})
	require.NoError(t, err)

	// Someone renames the role and adds a description in the Jira UI.
	fake.objects["role"][created.ID]["name"] = "Renamed"
	fake.objects["role"][created.ID]["description"] = "UI edit"
	read, err := server.Read(p.ReadRequest{ID: created.ID, Urn: urn, Properties: created.Properties})
	require.NoError(t, err)
	assert.Equal(t, created.ID, read.ID)
	assert.Equal(t, "Renamed", read.Inputs.Get("name").AsString())
	assert.Equal(t, "UI edit", read.Inputs.Get("description").AsString())

	// Deleted outside Pulumi: Read answers an empty id.
	delete(fake.objects["role"], created.ID)
	gone, err := server.Read(p.ReadRequest{ID: created.ID, Urn: urn, Properties: created.Properties})
	require.NoError(t, err)
	assert.Empty(t, gone.ID)
}

func TestReadKeepsUnsetOptionalInputsUnset(t *testing.T) {
	server, _ := newServer(t)
	urn := presource.NewURN("test", "provider", "", token("Filter"), "f")
	created, err := server.Create(p.CreateRequest{Urn: urn, Properties: props(map[string]any{"name": "F", "jql": "project = SUP"})})
	require.NoError(t, err)
	read, err := server.Read(p.ReadRequest{ID: created.ID, Urn: urn, Properties: created.Properties})
	require.NoError(t, err)
	for _, k := range []string{"description", "favourite"} {
		v, ok := read.Inputs.GetOk(k)
		assert.Truef(t, !ok || v.IsNull(), "%s stays unset, got %v", k, v)
	}
}

func TestProjectDeleteUsesTrashByDefault(t *testing.T) {
	server, fake := newServer(t)
	urn := presource.NewURN("test", "provider", "", token("Project"), "p")
	created, err := server.Create(p.CreateRequest{Urn: urn, Properties: props(map[string]any{
		"key": "SUP", "name": "Support", "projectTypeKey": "software", "leadAccountId": "acc-1",
	})})
	require.NoError(t, err)
	require.NoError(t, server.Delete(p.DeleteRequest{ID: created.ID, Urn: urn, Properties: created.Properties}))
	assert.Contains(t, fake.requests, "DELETE /rest/api/3/project/"+created.ID)
}

func TestConfigureRequiresCredentials(t *testing.T) {
	t.Setenv("JIRA_SITE_URL", "")
	t.Setenv("JIRA_EMAIL", "")
	t.Setenv("JIRA_API_TOKEN", "")
	prov, err := New()
	require.NoError(t, err)
	server, err := integration.NewServer(context.Background(), Name, semver.MustParse("0.0.1"), integration.WithProvider(prov))
	require.NoError(t, err)
	err = server.Configure(p.ConfigureRequest{Args: property.NewMap(map[string]property.Value{"siteUrl": property.New("https://x.atlassian.net")})})
	assert.ErrorContains(t, err, "apiToken")
}

func TestConfigureFallsBackToEnvironment(t *testing.T) {
	_, url := newFakeJira(t)
	t.Setenv("JIRA_SITE_URL", url)
	t.Setenv("JIRA_EMAIL", "bot@example.com")
	t.Setenv("JIRA_API_TOKEN", "token")
	prov, err := New()
	require.NoError(t, err)
	server, err := integration.NewServer(context.Background(), Name, semver.MustParse("0.0.1"), integration.WithProvider(prov))
	require.NoError(t, err)
	require.NoError(t, server.Configure(p.ConfigureRequest{Args: property.Map{}}))
	urn := presource.NewURN("test", "provider", "", token("Group"), "g")
	_, err = server.Create(p.CreateRequest{Urn: urn, Properties: props(map[string]any{"name": "agents"})})
	require.NoError(t, err)
}

func create(t *testing.T, server integration.Server, resource string, inputs map[string]any) p.CreateResponse {
	t.Helper()
	urn := presource.NewURN("test", "provider", "", token(resource), resource)
	check, err := server.Check(p.CheckRequest{Urn: urn, Inputs: props(inputs)})
	require.NoError(t, err)
	require.Empty(t, check.Failures)
	out, err := server.Create(p.CreateRequest{Urn: urn, Properties: check.Inputs})
	require.NoError(t, err)
	return out
}

func update(t *testing.T, server integration.Server, resource string, created p.CreateResponse, inputs map[string]any) p.UpdateResponse {
	t.Helper()
	urn := presource.NewURN("test", "provider", "", token(resource), resource)
	check, err := server.Check(p.CheckRequest{Urn: urn, State: created.Properties, Inputs: props(inputs)})
	require.NoError(t, err)
	out, err := server.Update(p.UpdateRequest{ID: created.ID, Urn: urn, State: created.Properties, Inputs: check.Inputs})
	require.NoError(t, err)
	return out
}

func read(t *testing.T, server integration.Server, resource, id string, state property.Map) p.ReadResponse {
	t.Helper()
	urn := presource.NewURN("test", "provider", "", token(resource), resource)
	out, err := server.Read(p.ReadRequest{ID: id, Urn: urn, Properties: state})
	require.NoError(t, err)
	return out
}

func strings_(v property.Value) []string {
	var out []string
	for _, x := range v.AsArray().AsSlice() {
		out = append(out, x.AsString())
	}
	return out
}

func TestPriorityDeleteWaitsForTask(t *testing.T) {
	server, fake := newServer(t)
	created := create(t, server, "Priority", map[string]any{"name": "Urgent", "statusColor": "#FF5630"})
	urn := presource.NewURN("test", "provider", "", token("Priority"), "Priority")
	require.NoError(t, server.Delete(p.DeleteRequest{ID: created.ID, Urn: urn, Properties: created.Properties}))
	assert.Equal(t, 0, fake.count("priority"))
	polls := 0
	for _, n := range fake.taskPolls {
		polls += n
	}
	assert.Equal(t, 4, polls, "polled the scheme update task and the delete task until COMPLETE")
}

func TestIssueTypeSchemeMembership(t *testing.T) {
	server, fake := newServer(t)
	created := create(t, server, "IssueTypeScheme", map[string]any{"name": "S", "issueTypeIds": []string{"1", "2"}, "defaultIssueTypeId": "1"})
	updated := update(t, server, "IssueTypeScheme", created, map[string]any{"name": "S", "issueTypeIds": []string{"2", "3"}, "defaultIssueTypeId": "3"})
	assert.ElementsMatch(t, []string{"2", "3"}, fake.schemeTypes[created.ID])
	assert.Equal(t, "3", fake.get("issuetypescheme", created.ID)["defaultIssueTypeId"])
	// Jira returns its own order; refresh keeps the declared order when the set is equal.
	fake.schemeTypes[created.ID] = []string{"3", "2"}
	got := read(t, server, "IssueTypeScheme", created.ID, updated.Properties)
	assert.Equal(t, []string{"2", "3"}, strings_(got.Inputs.Get("issueTypeIds")))
	// A type added in the UI shows up as drift.
	fake.schemeTypes[created.ID] = append(fake.schemeTypes[created.ID], "4")
	got = read(t, server, "IssueTypeScheme", created.ID, updated.Properties)
	assert.Equal(t, []string{"2", "3", "4"}, strings_(got.Inputs.Get("issueTypeIds")))
}

func TestPermissionSchemeGrantsAreAuthoritative(t *testing.T) {
	server, fake := newServer(t)
	grants := []map[string]any{
		{"permission": "BROWSE_PROJECTS", "holderType": "group", "holderParameter": "g-1"},
		{"permission": "ADMINISTER_PROJECTS", "holderType": "projectRole", "holderParameter": "10002"},
	}
	created := create(t, server, "PermissionScheme", map[string]any{"name": "P", "permissions": grants})
	sent := fake.get("permissionscheme", created.ID)["permissions"].([]any)
	require.Len(t, sent, 2)
	holder := sent[0].(map[string]any)["holder"].(map[string]any)
	assert.Equal(t, "g-1", holder["value"])
	assert.NotContains(t, holder, "parameter", "value is the recommended holder field")

	// Reordered by Jira: no drift.
	fake.get("permissionscheme", created.ID)["permissions"] = []any{sent[1], sent[0]}
	got := read(t, server, "PermissionScheme", created.ID, created.Properties)
	first := got.Inputs.Get("permissions").AsArray().Get(0).AsMap()
	assert.Equal(t, "BROWSE_PROJECTS", first.Get("permission").AsString())

	update(t, server, "PermissionScheme", created, map[string]any{"name": "P", "permissions": grants[:1]})
	assert.Len(t, fake.get("permissionscheme", created.ID)["permissions"], 1, "update replaces all grants")
}

func TestCustomFieldContextLifecycle(t *testing.T) {
	server, fake := newServer(t)
	field := create(t, server, "CustomField", map[string]any{"name": "Realm", "type": "com.atlassian.jira.plugin.system.customfieldtypes:textfield"})
	ctx := create(t, server, "CustomFieldContext", map[string]any{
		"fieldId": field.ID, "name": "Support", "projectIds": []string{"10000"}, "issueTypeIds": []string{"1", "2"},
	})
	require.Contains(t, ctx.ID, field.ID+"/")
	updated := update(t, server, "CustomFieldContext", ctx, map[string]any{
		"fieldId": field.ID, "name": "Support only", "projectIds": []string{"10000"}, "issueTypeIds": []string{"2", "3"},
	})
	stored := fake.contexts[ctx.ID]
	assert.Equal(t, "Support only", stored["name"])
	assert.ElementsMatch(t, []string{"2", "3"}, stored["issueTypeIds"])

	got := read(t, server, "CustomFieldContext", ctx.ID, updated.Properties)
	assert.Equal(t, []string{"10000"}, strings_(got.Inputs.Get("projectIds")))
	assert.Equal(t, []string{"2", "3"}, strings_(got.Inputs.Get("issueTypeIds")))

	urn := presource.NewURN("test", "provider", "", token("CustomFieldContext"), "CustomFieldContext")
	require.NoError(t, server.Delete(p.DeleteRequest{ID: ctx.ID, Urn: urn, Properties: updated.Properties}))
	assert.Empty(t, fake.contexts)
}

func TestCustomFieldContextProjectChangeReplaces(t *testing.T) {
	server, _ := newServer(t)
	field := create(t, server, "CustomField", map[string]any{"name": "Realm", "type": "t"})
	ctx := create(t, server, "CustomFieldContext", map[string]any{"fieldId": field.ID, "name": "C", "projectIds": []string{"1"}})
	urn := presource.NewURN("test", "provider", "", token("CustomFieldContext"), "CustomFieldContext")
	check, err := server.Check(p.CheckRequest{Urn: urn, State: ctx.Properties, Inputs: props(map[string]any{"fieldId": field.ID, "name": "C", "projectIds": []string{"2"}})})
	require.NoError(t, err)
	diff, err := server.Diff(p.DiffRequest{ID: ctx.ID, Urn: urn, State: ctx.Properties, Inputs: check.Inputs})
	require.NoError(t, err)
	assert.True(t, diff.HasChanges)
	replace := false
	for path, d := range diff.DetailedDiff {
		if strings.HasPrefix(path, "projectIds") && (d.Kind == p.UpdateReplace || d.Kind == p.AddReplace || d.Kind == p.DeleteReplace) {
			replace = true
		}
	}
	assert.True(t, replace, "projectIds change forces replacement: %v", diff.DetailedDiff)
	assert.True(t, diff.DeleteBeforeReplace, "Jira rejects two contexts on one project")

	// Same projects and issue types in another order: no change.
	check, err = server.Check(p.CheckRequest{Urn: urn, State: ctx.Properties, Inputs: props(map[string]any{"fieldId": field.ID, "name": "C", "projectIds": []string{"1"}})})
	require.NoError(t, err)
	diff, err = server.Diff(p.DiffRequest{ID: ctx.ID, Urn: urn, State: ctx.Properties, Inputs: check.Inputs})
	require.NoError(t, err)
	assert.False(t, diff.HasChanges, "%v", diff.DetailedDiff)
}

func TestServiceDeskOrganizationAndLink(t *testing.T) {
	server, fake := newServer(t)
	org := create(t, server, "ServiceDeskOrganization", map[string]any{"name": "Acme"})
	other := create(t, server, "ServiceDeskOrganization", map[string]any{"name": "Globex"})
	assert.Equal(t, "Acme", fake.orgs[org.ID])

	link := create(t, server, "ServiceDeskOrganizationLink", map[string]any{"serviceDeskId": "1", "organizationId": other.ID})
	create(t, server, "ServiceDeskOrganizationLink", map[string]any{"serviceDeskId": "1", "organizationId": org.ID})
	assert.Equal(t, "1/"+other.ID, link.ID)
	assert.Len(t, fake.deskOrgs["1"], 2)

	// The fake serves one organization per page, so this also covers pagination.
	got := read(t, server, "ServiceDeskOrganizationLink", "1/"+org.ID, property.Map{})
	assert.Equal(t, "1/"+org.ID, got.ID)

	urn := presource.NewURN("test", "provider", "", token("ServiceDeskOrganizationLink"), "l")
	require.NoError(t, server.Delete(p.DeleteRequest{ID: link.ID, Urn: urn, Properties: link.Properties}))
	assert.Equal(t, []string{org.ID}, fake.deskOrgs["1"])
	gone := read(t, server, "ServiceDeskOrganizationLink", link.ID, link.Properties)
	assert.Empty(t, gone.ID)

	urn = presource.NewURN("test", "provider", "", token("ServiceDeskOrganization"), "o")
	require.NoError(t, server.Delete(p.DeleteRequest{ID: other.ID, Urn: urn, Properties: other.Properties}))
	assert.NotContains(t, fake.orgs, other.ID)
}

func TestRequestTypeUsesExperimentalOptInAndReplacesOnChange(t *testing.T) {
	server, fake := newServer(t)
	inputs := map[string]any{"serviceDeskId": "1", "issueTypeId": "10010", "name": "Billing question", "helpText": "Invoices and payments"}
	rt := create(t, server, "RequestType", inputs)
	require.True(t, strings.HasPrefix(rt.ID, "1/"))
	assert.Contains(t, fake.experimental, "POST /rest/servicedeskapi/servicedesk/1/requesttype")
	assert.Equal(t, 0, rt.Properties.Get("groupIds").AsArray().Len(), "new request types are in no portal group")

	got := read(t, server, "RequestType", rt.ID, rt.Properties)
	assert.Equal(t, "Billing question", got.Inputs.Get("name").AsString())
	assert.Equal(t, "Invoices and payments", got.Inputs.Get("helpText").AsString())

	urn := presource.NewURN("test", "provider", "", token("RequestType"), "RequestType")
	changed := props(map[string]any{"serviceDeskId": "1", "issueTypeId": "10010", "name": "Billing"})
	check, err := server.Check(p.CheckRequest{Urn: urn, State: rt.Properties, Inputs: changed})
	require.NoError(t, err)
	diff, err := server.Diff(p.DiffRequest{ID: rt.ID, Urn: urn, State: rt.Properties, Inputs: check.Inputs})
	require.NoError(t, err)
	require.True(t, diff.HasChanges)
	for path, d := range diff.DetailedDiff {
		assert.Containsf(t, []p.DiffKind{p.UpdateReplace, p.AddReplace, p.DeleteReplace}, d.Kind, "%s must replace (no update API)", path)
	}

	require.NoError(t, server.Delete(p.DeleteRequest{ID: rt.ID, Urn: urn, Properties: rt.Properties}))
	assert.Empty(t, fake.requestTypes)
	assert.Contains(t, fake.experimental, "DELETE /rest/servicedeskapi/servicedesk/1/requesttype/"+strings.TrimPrefix(rt.ID, "1/"))
}

func TestFormTemplateLifecycle(t *testing.T) {
	server, fake := newServer(t)
	design := `{"conditions":{},"layout":[],"questions":{"1":{"type":"ts","label":"Realm"}},"sections":{},"settings":{"name":"Support intake"}}`
	form := create(t, server, "FormTemplate", map[string]any{"project": "SUP", "design": design})
	require.True(t, strings.HasPrefix(form.ID, "SUP/form-"))
	assert.Equal(t, 1, fake.tenantCalls, "cloud id resolved from tenant_info")
	stored := fake.forms[form.ID]["design"].(map[string]any)
	assert.Equal(t, "Support intake", stored["settings"].(map[string]any)["name"])

	next := strings.Replace(design, "Support intake", "Support intake v2", 1)
	update(t, server, "FormTemplate", form, map[string]any{"project": "SUP", "design": next})
	assert.Equal(t, "Support intake v2", fake.forms[form.ID]["design"].(map[string]any)["settings"].(map[string]any)["name"])
	assert.Equal(t, 1, fake.tenantCalls, "cloud id is cached")

	// Import: no prior state, the remote design is taken.
	imported := read(t, server, "FormTemplate", form.ID, property.Map{})
	assert.Contains(t, imported.Inputs.Get("design").AsString(), "Support intake v2")

	urn := presource.NewURN("test", "provider", "", token("FormTemplate"), "f")
	require.NoError(t, server.Delete(p.DeleteRequest{ID: form.ID, Urn: urn, Properties: form.Properties}))
	assert.Empty(t, fake.forms)

	_, err := server.Check(p.CheckRequest{Urn: urn, Inputs: props(map[string]any{"project": "SUP", "design": "{nope"})})
	require.NoError(t, err)
	_, err = server.Create(p.CreateRequest{Urn: urn, Properties: props(map[string]any{"project": "SUP", "design": "{nope"})})
	assert.ErrorContains(t, err, "design is not valid JSON")
}

func TestAutomationRuleLifecycle(t *testing.T) {
	server, fake := newServer(t)
	rule := `{"name":"Notify support on new request","trigger":{"type":"jira.issue.event.trigger:created"},"components":[]}`
	created := create(t, server, "AutomationRule", map[string]any{"rule": rule})
	assert.Equal(t, "ENABLED", fake.rules[created.ID]["state"], "enabled by default")

	// Disabled in the UI: refresh reports it.
	fake.rules[created.ID]["state"] = "DISABLED"
	got := read(t, server, "AutomationRule", created.ID, created.Properties)
	assert.False(t, got.Inputs.Get("enabled").AsBool())
	fake.rules[created.ID]["state"] = "ENABLED"

	update(t, server, "AutomationRule", created, map[string]any{"rule": strings.Replace(rule, "Notify", "Ping", 1), "enabled": false})
	assert.Equal(t, "Ping support on new request", fake.rules[created.ID]["name"])
	assert.Equal(t, "DISABLED", fake.rules[created.ID]["state"])

	fake.rules[created.ID]["state"] = "ENABLED"
	urn := presource.NewURN("test", "provider", "", token("AutomationRule"), "r")
	require.NoError(t, server.Delete(p.DeleteRequest{ID: created.ID, Urn: urn, Properties: created.Properties}))
	assert.Empty(t, fake.rules, "an enabled rule is disabled, then deleted")
}

func TestCloudIDFromConfigIsCheckedOnce(t *testing.T) {
	fake, url := newFakeJira(t)
	prov, err := New()
	require.NoError(t, err)
	server, err := integration.NewServer(context.Background(), Name, semver.MustParse("0.0.1"), integration.WithProvider(prov))
	require.NoError(t, err)
	require.NoError(t, server.Configure(p.ConfigureRequest{Args: property.NewMap(map[string]property.Value{
		"siteUrl": property.New(url), "email": property.New("bot@example.com"), "apiToken": property.New("token"),
		"cloudId": property.New("cloud-1"), "apiGatewayUrl": property.New(url),
	})}))
	create(t, server, "AutomationRule", map[string]any{"rule": `{"name":"x"}`})
	create(t, server, "AutomationRule", map[string]any{"rule": `{"name":"y"}`})
	assert.Equal(t, 1, fake.tenantCalls, "the configured cloud id is checked against the site once")
}

func TestUseAPIGatewayRoutesThroughExJira(t *testing.T) {
	fake, url := newFakeJira(t)
	prov, err := New()
	require.NoError(t, err)
	server, err := integration.NewServer(context.Background(), Name, semver.MustParse("0.0.1"), integration.WithProvider(prov))
	require.NoError(t, err)
	require.NoError(t, server.Configure(p.ConfigureRequest{Args: property.NewMap(map[string]property.Value{
		"siteUrl": property.New(url), "email": property.New("bot@example.com"), "apiToken": property.New("token"),
		"apiGatewayUrl": property.New(url), "useApiGateway": property.New(true),
	})}))
	assert.Equal(t, 1, fake.tenantCalls, "cloud id resolved at configure")

	// Platform API, including an async task whose Location is followed through the gateway.
	created := create(t, server, "Priority", map[string]any{"name": "Urgent", "statusColor": "#FF5630"})
	urn := presource.NewURN("test", "provider", "", token("Priority"), "Priority")
	require.NoError(t, server.Delete(p.DeleteRequest{ID: created.ID, Urn: urn, Properties: created.Properties}))
	assert.Equal(t, 0, fake.count("priority"))
	// JSM API.
	create(t, server, "ServiceDeskOrganization", map[string]any{"name": "Acme"})
	// create + scheme list + scheme update + 2 scheme task polls + delete + 2 task polls + organization
	assert.Equal(t, 9, fake.gatewayCalls)
}
