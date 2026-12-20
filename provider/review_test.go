package provider

// Tests for the findings of the v0.1.0 review: preview with unknown inputs, clearing
// removed optional inputs, Filter deletion, partial creates, replacement rules.

import (
	"context"
	"reflect"
	"testing"

	"github.com/blang/semver"
	p "github.com/pulumi/pulumi-go-provider"
	"github.com/pulumi/pulumi-go-provider/integration"
	presource "github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func urnOf(resource string) presource.URN {
	return presource.NewURN("test", "provider", "", token(resource), resource)
}

// withUnknown returns the inputs with the named keys unknown, as in a preview where
// they come from resources not created yet.
func withUnknown(m map[string]any, keys ...string) property.Map {
	values := props(m).AsMap()
	for _, k := range keys {
		values[k] = property.New(property.Computed)
	}
	return property.NewMap(values)
}

func TestPreviewAcceptsUnknownInputs(t *testing.T) {
	cases := []struct {
		resource string
		inputs   map[string]any
		unknown  string
	}{
		{"ScreenScheme", map[string]any{"name": "S"}, "defaultScreenId"},
		{"ScreenScheme", map[string]any{"name": "S", "defaultScreenId": "1"}, "viewScreenId"},
		{"ProjectVersion", map[string]any{"name": "v1"}, "projectId"},
		{"Project", map[string]any{"key": "SUP", "name": "S", "projectTypeKey": "software", "leadAccountId": "a"}, "categoryId"},
		{"ServiceDeskOrganizationLink", map[string]any{"serviceDeskId": "1"}, "organizationId"},
		{"FormTemplate", map[string]any{"project": "SUP"}, "design"},
		{"AutomationRule", map[string]any{}, "rule"},
	}
	for _, tc := range cases {
		t.Run(tc.resource+"/"+tc.unknown, func(t *testing.T) {
			server, fake := newServer(t)
			_, err := server.Create(p.CreateRequest{Urn: urnOf(tc.resource), Properties: withUnknown(tc.inputs, tc.unknown), DryRun: true})
			require.NoError(t, err, "preview with an unknown %s", tc.unknown)
			assert.Empty(t, fake.requests, "a preview calls nothing")
		})
	}
}

func TestPreviewUpdateAcceptsUnknownInputs(t *testing.T) {
	server, _ := newServer(t)
	scheme := create(t, server, "ScreenScheme", map[string]any{"name": "S", "defaultScreenId": "1"})
	_, err := server.Update(p.UpdateRequest{ID: scheme.ID, Urn: urnOf("ScreenScheme"), State: scheme.Properties,
		Inputs: withUnknown(map[string]any{"name": "S"}, "defaultScreenId"), DryRun: true})
	require.NoError(t, err)
	form := create(t, server, "FormTemplate", map[string]any{"project": "SUP", "design": `{}`})
	_, err = server.Update(p.UpdateRequest{ID: form.ID, Urn: urnOf("FormTemplate"), State: form.Properties,
		Inputs: withUnknown(map[string]any{"project": "SUP"}, "design"), DryRun: true})
	require.NoError(t, err)
}

func TestRemovedOptionalInputsAreCleared(t *testing.T) {
	cases := []struct {
		resource, collection string
		create, update       map[string]any
		cleared              map[string]any // field -> value Jira must hold; nil means absent
	}{
		{"ProjectCategory", "projectCategory", map[string]any{"name": "C", "description": "d"}, map[string]any{"name": "C"},
			map[string]any{"description": ""}},
		{"Project", "project",
			map[string]any{"key": "SUP", "name": "S", "projectTypeKey": "software", "leadAccountId": "a", "description": "d", "url": "https://x", "categoryId": "10001"},
			map[string]any{"key": "SUP", "name": "S", "projectTypeKey": "software", "leadAccountId": "a"},
			map[string]any{"description": "", "url": "", "categoryId": nil}},
		{"Component", "component",
			map[string]any{"project": "SUP", "name": "C", "description": "d", "leadAccountId": "a"},
			map[string]any{"project": "SUP", "name": "C"},
			map[string]any{"description": "", "leadAccountId": nil}},
		{"ProjectVersion", "version",
			map[string]any{"projectId": "10000", "name": "v1", "description": "d", "startDate": "2027-01-01", "releaseDate": "2027-02-01", "released": true},
			map[string]any{"projectId": "10000", "name": "v1"},
			map[string]any{"description": "", "startDate": nil, "releaseDate": nil, "released": false}},
		{"IssueType", "issuetype", map[string]any{"name": "I", "description": "d"}, map[string]any{"name": "I"},
			map[string]any{"description": ""}},
		{"ProjectRole", "role", map[string]any{"name": "R", "description": "d"}, map[string]any{"name": "R2"},
			map[string]any{"description": "", "name": "R2"}},
		{"Screen", "screens", map[string]any{"name": "S", "description": "d"}, map[string]any{"name": "S"},
			map[string]any{"description": ""}},
		{"CustomField", "field",
			map[string]any{"name": "F", "type": "t", "searcherKey": "s", "description": "d"},
			map[string]any{"name": "F", "type": "t"},
			map[string]any{"searcherKey": nil, "description": ""}},
		{"Filter", "filter",
			map[string]any{"name": "F", "jql": "x", "description": "d", "favourite": true},
			map[string]any{"name": "F", "jql": "x"},
			map[string]any{"description": "", "favourite": false}},
		{"Priority", "priority", map[string]any{"name": "P", "statusColor": "#000000", "description": "d"},
			map[string]any{"name": "P", "statusColor": "#000000"}, map[string]any{"description": ""}},
		{"IssueTypeScheme", "issuetypescheme",
			map[string]any{"name": "S", "issueTypeIds": []string{"1"}, "defaultIssueTypeId": "1", "description": "d"},
			map[string]any{"name": "S", "issueTypeIds": []string{"1"}},
			map[string]any{"defaultIssueTypeId": nil, "description": ""}},
		{"PermissionScheme", "permissionscheme",
			map[string]any{"name": "S", "description": "d", "permissions": []map[string]any{{"permission": "BROWSE_PROJECTS", "holderType": "anyone"}}},
			map[string]any{"name": "S", "permissions": []map[string]any{{"permission": "BROWSE_PROJECTS", "holderType": "anyone"}}},
			map[string]any{"description": ""}},
	}
	for _, tc := range cases {
		t.Run(tc.resource, func(t *testing.T) {
			server, fake := newServer(t)
			created := create(t, server, tc.resource, tc.create)
			updated := update(t, server, tc.resource, created, tc.update)
			obj := fake.get(tc.collection, created.ID)
			for k, want := range tc.cleared {
				got, ok := obj[k]
				if want == nil {
					assert.Falsef(t, ok, "%s removed in Jira, still %v", k, got)
				} else {
					assert.Equalf(t, want, got, "%s in Jira", k)
				}
			}
			// A refresh then sees no drift: the removed inputs stay unset.
			got := read(t, server, tc.resource, created.ID, updated.Properties)
			for k := range tc.cleared {
				if _, kept := tc.update[k]; kept {
					continue
				}
				v, ok := got.Inputs.GetOk(k)
				assert.Truef(t, !ok || v.IsNull(), "%s stays unset after refresh, got %v", k, v)
			}
		})
	}
}

func TestScreenSchemeRemovedMappingIsCleared(t *testing.T) {
	server, fake := newServer(t)
	created := create(t, server, "ScreenScheme", map[string]any{"name": "S", "defaultScreenId": "1", "viewScreenId": "2", "editScreenId": "3"})
	update(t, server, "ScreenScheme", created, map[string]any{"name": "S", "defaultScreenId": "1", "editScreenId": "3"})
	assert.Equal(t, map[string]any{"default": float64(1), "edit": float64(3)}, fake.get("screenscheme", created.ID)["screens"])
}

func TestCustomFieldContextDescriptionIsCleared(t *testing.T) {
	server, fake := newServer(t)
	field := create(t, server, "CustomField", map[string]any{"name": "F", "type": "t"})
	ctx := create(t, server, "CustomFieldContext", map[string]any{"fieldId": field.ID, "name": "C", "description": "d"})
	update(t, server, "CustomFieldContext", ctx, map[string]any{"fieldId": field.ID, "name": "C"})
	for _, c := range fake.contexts {
		assert.Equal(t, "", c["description"])
	}
}

func TestFilterDeleteKeepsAFilterABoardUses(t *testing.T) {
	server, fake := newServer(t)
	filter := create(t, server, "Filter", map[string]any{"name": "F", "jql": "x"})
	fake.boardFilters[filter.ID] = true
	err := server.Delete(p.DeleteRequest{ID: filter.ID, Urn: urnOf("Filter"), Properties: filter.Properties})
	assert.ErrorContains(t, err, "used by a board")
	assert.Equal(t, 1, fake.count("filter"))
}

func TestFilterGoneOutsidePulumi(t *testing.T) {
	server, fake := newServer(t)
	filter := create(t, server, "Filter", map[string]any{"name": "F", "jql": "x"})
	delete(fake.objects["filter"], filter.ID)
	assert.Empty(t, read(t, server, "Filter", filter.ID, filter.Properties).ID, "refresh drops it")
	require.NoError(t, server.Delete(p.DeleteRequest{ID: filter.ID, Urn: urnOf("Filter"), Properties: filter.Properties}))
}

func TestFilterFavouriteUsesItsEndpoint(t *testing.T) {
	server, fake := newServer(t)
	filter := create(t, server, "Filter", map[string]any{"name": "F", "jql": "x"})
	update(t, server, "Filter", filter, map[string]any{"name": "F", "jql": "x", "favourite": true})
	assert.Equal(t, true, fake.get("filter", filter.ID)["favourite"])
}

func TestAutomationRuleCreateFailureKeepsPartialState(t *testing.T) {
	server, fake := newServer(t)
	fake.failRuleState = true
	inputs := map[string]any{"rule": `{"name":"x"}`}
	resp, err := server.Create(p.CreateRequest{Urn: urnOf("AutomationRule"), Properties: props(inputs)})
	require.Error(t, err)
	require.NotEmpty(t, resp.ID, "the created rule stays in the state")
	require.NotNil(t, resp.PartialState)

	// The next update finishes the rule, even with unchanged inputs.
	fake.failRuleState = false
	update(t, server, "AutomationRule", p.CreateResponse{ID: resp.ID, Properties: resp.Properties}, inputs)
	assert.Equal(t, "ENABLED", fake.rules[resp.ID]["state"])
	assert.Len(t, fake.rules, 1)
}

func diffOf(t *testing.T, server integration.Server, resource string, state p.CreateResponse, inputs map[string]any) (p.DiffResponse, error) {
	t.Helper()
	check, err := server.Check(p.CheckRequest{Urn: urnOf(resource), State: state.Properties, Inputs: props(inputs)})
	require.NoError(t, err)
	return server.Diff(p.DiffRequest{ID: state.ID, Urn: urnOf(resource), State: state.Properties, Inputs: check.Inputs})
}

func replacing(d p.DiffResponse) bool {
	for _, x := range d.DetailedDiff {
		if x.Kind == p.UpdateReplace || x.Kind == p.AddReplace || x.Kind == p.DeleteReplace {
			return true
		}
	}
	return false
}

func TestProjectReplaceDeletesFirstAndNeedsEnableUndoFalse(t *testing.T) {
	server, _ := newServer(t)
	base := map[string]any{"key": "SUP", "name": "S", "projectTypeKey": "software", "leadAccountId": "a"}
	project := create(t, server, "Project", base)
	changed := map[string]any{"key": "SUP", "name": "S", "projectTypeKey": "business", "leadAccountId": "a"}
	_, err := diffOf(t, server, "Project", project, changed)
	assert.ErrorContains(t, err, "enableUndo: false", "a trashed project keeps its key")

	base["enableUndo"], changed["enableUndo"] = false, false
	permanent := create(t, server, "Project", base)
	d, err := diffOf(t, server, "Project", permanent, changed)
	require.NoError(t, err)
	assert.True(t, replacing(d))
	assert.True(t, d.DeleteBeforeReplace, "the old project frees its key first")

	changed["projectTypeKey"], changed["key"] = "software", "HELP"
	d, err = diffOf(t, server, "Project", permanent, changed)
	require.NoError(t, err)
	assert.True(t, d.HasChanges)
	assert.False(t, replacing(d), "a key rename is an update")
}

func TestComponentAndFormFollowProjectKeyRename(t *testing.T) {
	server, _ := newServer(t)
	project := create(t, server, "Project", map[string]any{"key": "SUP", "name": "S", "projectTypeKey": "software", "leadAccountId": "a"})
	other := create(t, server, "Project", map[string]any{"key": "OPS", "name": "O", "projectTypeKey": "software", "leadAccountId": "a"})
	component := create(t, server, "Component", map[string]any{"project": "SUP", "name": "C"})
	form := create(t, server, "FormTemplate", map[string]any{"project": "SUP", "design": `{}`})
	update(t, server, "Project", project, map[string]any{"key": "HELP", "name": "S", "projectTypeKey": "software", "leadAccountId": "a"})

	for _, tc := range []struct {
		resource string
		state    p.CreateResponse
		extra    map[string]any
	}{{"Component", component, map[string]any{"name": "C"}}, {"FormTemplate", form, map[string]any{"design": `{}`}}} {
		for ref, wantReplace := range map[string]bool{"HELP": false, project.ID: false, "OPS": true, other.ID: true} {
			inputs := map[string]any{"project": ref}
			for k, v := range tc.extra {
				inputs[k] = v
			}
			d, err := diffOf(t, server, tc.resource, tc.state, inputs)
			require.NoError(t, err)
			assert.Truef(t, d.HasChanges, "%s project %s", tc.resource, ref)
			assert.Equalf(t, wantReplace, replacing(d), "%s project SUP -> %s replaces", tc.resource, ref)
		}
	}
}

// When the project is replaced, its id is unknown during preview: dependents that
// cannot move between projects must answer that they are replaced too.
func TestUnknownProjectReplacesDependents(t *testing.T) {
	server, _ := newServer(t)
	project := create(t, server, "Project", map[string]any{"key": "SUP", "name": "S", "projectTypeKey": "software", "leadAccountId": "a"})
	component := create(t, server, "Component", map[string]any{"project": project.ID, "name": "C"})
	form := create(t, server, "FormTemplate", map[string]any{"project": project.ID, "design": `{}`})
	for _, tc := range []struct {
		resource string
		state    p.CreateResponse
		inputs   map[string]any
	}{{"Component", component, map[string]any{"name": "C"}}, {"FormTemplate", form, map[string]any{"design": `{}`}}} {
		check, err := server.Check(p.CheckRequest{Urn: urnOf(tc.resource), State: tc.state.Properties, Inputs: withUnknown(tc.inputs, "project")})
		require.NoError(t, err)
		d, err := server.Diff(p.DiffRequest{ID: tc.state.ID, Urn: urnOf(tc.resource), State: tc.state.Properties, Inputs: check.Inputs})
		require.NoError(t, err)
		assert.Truef(t, replacing(d), "%s with an unknown project is replaced: %v", tc.resource, d.DetailedDiff)
	}
}

func TestComponentWithProjectIDKeepsTheID(t *testing.T) {
	server, fake := newServer(t)
	project := create(t, server, "Project", map[string]any{"key": "SUP", "name": "S", "projectTypeKey": "software", "leadAccountId": "a"})
	component := create(t, server, "Component", map[string]any{"project": project.ID, "name": "C"})
	assert.Equal(t, "SUP", fake.get("component", component.ID)["project"], "Jira gets the key")
	got := read(t, server, "Component", component.ID, component.Properties)
	assert.Equal(t, project.ID, got.Inputs.Get("project").AsString())
}

func TestListsAreComparedAsSets(t *testing.T) {
	server, _ := newServer(t)
	scheme := create(t, server, "IssueTypeScheme", map[string]any{"name": "S", "issueTypeIds": []string{"1", "2"}})
	d, err := diffOf(t, server, "IssueTypeScheme", scheme, map[string]any{"name": "S", "issueTypeIds": []string{"2", "1"}})
	require.NoError(t, err)
	assert.False(t, d.HasChanges, "%v", d.DetailedDiff)
	d, err = diffOf(t, server, "IssueTypeScheme", scheme, map[string]any{"name": "S", "issueTypeIds": []string{"2", "3"}})
	require.NoError(t, err)
	assert.True(t, d.HasChanges)

	a := map[string]any{"permission": "BROWSE_PROJECTS", "holderType": "anyone"}
	b := map[string]any{"permission": "CREATE_ISSUES", "holderType": "group", "holderParameter": "g-1"}
	perms := create(t, server, "PermissionScheme", map[string]any{"name": "S", "permissions": []map[string]any{a, b}})
	d, err = diffOf(t, server, "PermissionScheme", perms, map[string]any{"name": "S", "permissions": []map[string]any{b, a}})
	require.NoError(t, err)
	assert.False(t, d.HasChanges, "%v", d.DetailedDiff)
}

// TestDiffInputsSeesEveryField changes each input of the resources with a custom Diff
// and expects it in the diff, so no field can become a silent no-op.
func TestDiffInputsSeesEveryField(t *testing.T) {
	for _, args := range []any{ProjectArgs{}, ComponentArgs{}, FormTemplateArgs{}, IssueTypeSchemeArgs{}, PermissionSchemeArgs{}, CustomFieldContextArgs{}} {
		typ := reflect.TypeOf(args)
		for _, f := range inputFields(typ) {
			old, changed := reflect.New(typ).Elem(), reflect.New(typ).Elem()
			setSample(old.FieldByIndex(f.index), "a")
			setSample(changed.FieldByIndex(f.index), "b")
			name := f.tag
			if i := len(name); i > 0 {
				for j, c := range name {
					if c == ',' {
						name = name[:j]
						break
					}
				}
			}
			diff := diffInputs(old.Interface(), changed.Interface(), diffSpec{})
			assert.Containsf(t, diff, name, "%s.%s", typ.Name(), name)
		}
	}
}

func setSample(v reflect.Value, s string) {
	switch v.Kind() {
	case reflect.String:
		v.SetString(s)
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		setSample(v.Elem(), s)
	case reflect.Bool:
		v.SetBool(s == "b")
	case reflect.Int:
		v.SetInt(int64(len(s) + int(s[0])))
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		setSample(v.Index(0), s)
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				setSample(v.Field(i), s)
			}
		}
	}
}

func TestProjectCreateAdoptsTheProjectAfterALostAnswer(t *testing.T) {
	server, fake := newServer(t)
	fake.dropProjectPost = true
	project := create(t, server, "Project", map[string]any{"key": "SUP", "name": "S", "projectTypeKey": "software", "leadAccountId": "a"})
	assert.NotEmpty(t, project.ID)
	assert.Equal(t, 1, fake.count("project"), "no duplicate")
}

func TestPriorityFallsBackToASystemAvatar(t *testing.T) {
	server, fake := newServer(t)
	fake.rejectIconURL = true
	prio := create(t, server, "Priority", map[string]any{"name": "P", "statusColor": "#000000"})
	assert.Equal(t, float64(10551), fake.get("priority", prio.ID)["avatarId"])
}

func TestConfigureRefusesACloudIDOfAnotherSite(t *testing.T) {
	fake, url := newFakeJira(t)
	fake.cloudID = "cloud-of-the-site"
	prov, err := New()
	require.NoError(t, err)
	server, err := integration.NewServer(context.Background(), Name, semver.MustParse("0.0.1"), integration.WithProvider(prov))
	require.NoError(t, err)
	err = server.Configure(p.ConfigureRequest{Args: property.NewMap(map[string]property.Value{
		"siteUrl": property.New(url), "email": property.New("bot@example.com"), "apiToken": property.New("token"),
		"cloudId": property.New("cloud-1"), "apiGatewayUrl": property.New(url), "useApiGateway": property.New(true),
	})})
	assert.ErrorContains(t, err, "is not the cloud id of")
}
