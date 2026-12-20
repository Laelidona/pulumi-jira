package provider

import (
	"context"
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
		"siteUrl":  property.New(url),
		"email":    property.New("bot@example.com"),
		"apiToken": property.New("token"),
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
							if k == "projectId" || k == "categoryId" || k == "type" || k == "project" || k == "projectTypeKey" {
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
