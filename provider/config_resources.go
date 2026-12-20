package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/pulumi/pulumi-go-provider/infer"

	"github.com/Laelidona/pulumi-jira/internal/jira"
)

// ---------------------------------------------------------------------------
// IssueType

// IssueType manages a Jira issue type.
type IssueType struct{}

// IssueTypeArgs are the inputs of an IssueType.
type IssueTypeArgs struct {
	Name                   string  `pulumi:"name"`
	Description            *string `pulumi:"description,optional"`
	HierarchyLevel         *int    `pulumi:"hierarchyLevel,optional" provider:"replaceOnChanges"`
	AlternativeIssueTypeID *string `pulumi:"alternativeIssueTypeId,optional"`
}

// IssueTypeState is the state of an IssueType.
type IssueTypeState struct {
	IssueTypeArgs
}

// Annotate documents the resource.
func (r *IssueType) Annotate(a infer.Annotator) {
	a.SetToken("index", "IssueType")
	a.Describe(r, "A Jira issue type (REST API v3 `/issuetype`).")
}

// Annotate documents the inputs.
func (a *IssueTypeArgs) Annotate(an infer.Annotator) {
	an.Describe(&a.HierarchyLevel, "0 for a standard issue type (default), -1 for a sub-task. Changing it replaces the issue type.")
	an.Describe(&a.AlternativeIssueTypeID, "On delete, move existing issues to this issue type.")
}

// Create creates the issue type.
func (*IssueType) Create(ctx context.Context, req infer.CreateRequest[IssueTypeArgs]) (infer.CreateResponse[IssueTypeState], error) {
	state := IssueTypeState{req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[IssueTypeState]{Output: state}, nil
	}
	body := map[string]any{"name": req.Inputs.Name}
	if req.Inputs.Description != nil {
		body["description"] = *req.Inputs.Description
	}
	if req.Inputs.HierarchyLevel != nil {
		body["hierarchyLevel"] = *req.Inputs.HierarchyLevel
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := client(ctx).Do(ctx, http.MethodPost, "/issuetype", nil, body, &out); err != nil {
		return infer.CreateResponse[IssueTypeState]{}, err
	}
	return infer.CreateResponse[IssueTypeState]{ID: out.ID, Output: state}, nil
}

// Read refreshes the issue type.
func (*IssueType) Read(ctx context.Context, req infer.ReadRequest[IssueTypeArgs, IssueTypeState]) (infer.ReadResponse[IssueTypeArgs, IssueTypeState], error) {
	var out struct {
		Name           string `json:"name"`
		Description    string `json:"description"`
		HierarchyLevel int    `json:"hierarchyLevel"`
	}
	if err := client(ctx).Do(ctx, http.MethodGet, "/issuetype/"+url.PathEscape(req.ID), nil, nil, &out); err != nil {
		if isGone(err) {
			return infer.ReadResponse[IssueTypeArgs, IssueTypeState]{}, nil
		}
		return infer.ReadResponse[IssueTypeArgs, IssueTypeState]{}, err
	}
	prev := req.State.IssueTypeArgs
	args := IssueTypeArgs{
		Name:                   out.Name,
		Description:            refreshed(prev.Description, out.Description),
		HierarchyLevel:         refreshed(prev.HierarchyLevel, out.HierarchyLevel),
		AlternativeIssueTypeID: prev.AlternativeIssueTypeID,
	}
	return infer.ReadResponse[IssueTypeArgs, IssueTypeState]{ID: req.ID, Inputs: args, State: IssueTypeState{args}}, nil
}

// Update changes name or description.
func (*IssueType) Update(ctx context.Context, req infer.UpdateRequest[IssueTypeArgs, IssueTypeState]) (infer.UpdateResponse[IssueTypeState], error) {
	state := IssueTypeState{req.Inputs}
	if req.DryRun {
		return infer.UpdateResponse[IssueTypeState]{Output: state}, nil
	}
	body := map[string]any{"name": req.Inputs.Name}
	setOpt(body, "description", req.Inputs.Description, req.State.Description, "")
	err := client(ctx).Do(ctx, http.MethodPut, "/issuetype/"+url.PathEscape(req.ID), nil, body, nil)
	return infer.UpdateResponse[IssueTypeState]{Output: state}, err
}

// Delete removes the issue type.
func (*IssueType) Delete(ctx context.Context, req infer.DeleteRequest[IssueTypeState]) (infer.DeleteResponse, error) {
	var q url.Values
	if alt := req.State.AlternativeIssueTypeID; alt != nil && *alt != "" {
		q = url.Values{"alternativeIssueTypeId": {*alt}}
	}
	err := client(ctx).Do(ctx, http.MethodDelete, "/issuetype/"+url.PathEscape(req.ID), q, nil, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

// ---------------------------------------------------------------------------
// Group

// Group manages a Jira (site) group. Membership is not managed here.
type Group struct{}

// GroupArgs are the inputs of a Group.
type GroupArgs struct {
	Name string `pulumi:"name" provider:"replaceOnChanges"`
}

// GroupState is the state of a Group.
type GroupState struct {
	GroupArgs
}

// Annotate documents the resource.
func (r *Group) Annotate(a infer.Annotator) {
	a.SetToken("index", "Group")
	a.Describe(r, "A group (REST API v3 `/group`). The resource id is the groupId. Groups cannot be renamed through the API, so a name change replaces the group.")
}

// Create creates the group.
func (*Group) Create(ctx context.Context, req infer.CreateRequest[GroupArgs]) (infer.CreateResponse[GroupState], error) {
	state := GroupState{req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[GroupState]{Output: state}, nil
	}
	var out struct {
		GroupID string `json:"groupId"`
	}
	if err := client(ctx).Do(ctx, http.MethodPost, "/group", nil, map[string]string{"name": req.Inputs.Name}, &out); err != nil {
		return infer.CreateResponse[GroupState]{}, err
	}
	return infer.CreateResponse[GroupState]{ID: out.GroupID, Output: state}, nil
}

// Read refreshes the group.
func (*Group) Read(ctx context.Context, req infer.ReadRequest[GroupArgs, GroupState]) (infer.ReadResponse[GroupArgs, GroupState], error) {
	var out struct {
		Values []struct {
			GroupID string `json:"groupId"`
			Name    string `json:"name"`
		} `json:"values"`
	}
	q := url.Values{"groupId": {req.ID}}
	if err := client(ctx).Do(ctx, http.MethodGet, "/group/bulk", q, nil, &out); err != nil {
		if isGone(err) {
			return infer.ReadResponse[GroupArgs, GroupState]{}, nil
		}
		return infer.ReadResponse[GroupArgs, GroupState]{}, err
	}
	for _, g := range out.Values {
		if g.GroupID == req.ID {
			args := GroupArgs{Name: g.Name}
			return infer.ReadResponse[GroupArgs, GroupState]{ID: req.ID, Inputs: args, State: GroupState{args}}, nil
		}
	}
	return infer.ReadResponse[GroupArgs, GroupState]{}, nil
}

// Delete removes the group.
func (*Group) Delete(ctx context.Context, req infer.DeleteRequest[GroupState]) (infer.DeleteResponse, error) {
	err := client(ctx).Do(ctx, http.MethodDelete, "/group", url.Values{"groupId": {req.ID}}, nil, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

// ---------------------------------------------------------------------------
// ProjectRole

// ProjectRole manages a project role definition.
type ProjectRole struct{}

// ProjectRoleArgs are the inputs of a ProjectRole.
type ProjectRoleArgs struct {
	Name        string  `pulumi:"name"`
	Description *string `pulumi:"description,optional"`
}

// ProjectRoleState is the state of a ProjectRole.
type ProjectRoleState struct {
	ProjectRoleArgs
}

// Annotate documents the resource.
func (r *ProjectRole) Annotate(a infer.Annotator) {
	a.SetToken("index", "ProjectRole")
	a.Describe(r, "A project role definition (REST API v3 `/role`). Role actors are not managed here.")
}

// roleBody always sends a description: Jira's role update requires both fields.
func roleBody(a ProjectRoleArgs) map[string]string {
	b := map[string]string{"name": a.Name, "description": ""}
	if a.Description != nil {
		b["description"] = *a.Description
	}
	return b
}

// Create creates the role.
func (*ProjectRole) Create(ctx context.Context, req infer.CreateRequest[ProjectRoleArgs]) (infer.CreateResponse[ProjectRoleState], error) {
	state := ProjectRoleState{req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[ProjectRoleState]{Output: state}, nil
	}
	var out struct {
		ID int64 `json:"id"`
	}
	if err := client(ctx).Do(ctx, http.MethodPost, "/role", nil, roleBody(req.Inputs), &out); err != nil {
		return infer.CreateResponse[ProjectRoleState]{}, err
	}
	return infer.CreateResponse[ProjectRoleState]{ID: strconv.FormatInt(out.ID, 10), Output: state}, nil
}

// Read refreshes the role.
func (*ProjectRole) Read(ctx context.Context, req infer.ReadRequest[ProjectRoleArgs, ProjectRoleState]) (infer.ReadResponse[ProjectRoleArgs, ProjectRoleState], error) {
	var out struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := client(ctx).Do(ctx, http.MethodGet, "/role/"+url.PathEscape(req.ID), nil, nil, &out); err != nil {
		if isGone(err) {
			return infer.ReadResponse[ProjectRoleArgs, ProjectRoleState]{}, nil
		}
		return infer.ReadResponse[ProjectRoleArgs, ProjectRoleState]{}, err
	}
	args := ProjectRoleArgs{Name: out.Name, Description: refreshed(req.State.Description, out.Description)}
	return infer.ReadResponse[ProjectRoleArgs, ProjectRoleState]{ID: req.ID, Inputs: args, State: ProjectRoleState{args}}, nil
}

// Update replaces name and description (PUT is a full update).
func (*ProjectRole) Update(ctx context.Context, req infer.UpdateRequest[ProjectRoleArgs, ProjectRoleState]) (infer.UpdateResponse[ProjectRoleState], error) {
	state := ProjectRoleState{req.Inputs}
	if req.DryRun {
		return infer.UpdateResponse[ProjectRoleState]{Output: state}, nil
	}
	err := client(ctx).Do(ctx, http.MethodPut, "/role/"+url.PathEscape(req.ID), nil, roleBody(req.Inputs), nil)
	return infer.UpdateResponse[ProjectRoleState]{Output: state}, err
}

// Delete removes the role.
func (*ProjectRole) Delete(ctx context.Context, req infer.DeleteRequest[ProjectRoleState]) (infer.DeleteResponse, error) {
	err := client(ctx).Do(ctx, http.MethodDelete, "/role/"+url.PathEscape(req.ID), nil, nil, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

// ---------------------------------------------------------------------------
// Screen

// Screen manages a Jira screen.
type Screen struct{}

// ScreenArgs are the inputs of a Screen.
type ScreenArgs struct {
	Name        string  `pulumi:"name"`
	Description *string `pulumi:"description,optional"`
}

// ScreenState is the state of a Screen.
type ScreenState struct {
	ScreenArgs
}

// Annotate documents the resource.
func (r *Screen) Annotate(a infer.Annotator) {
	a.SetToken("index", "Screen")
	a.Describe(r, "A screen (REST API v3 `/screens`). Add tabs with ScreenTab.")
}

func screenBody(a ScreenArgs, prev *string) map[string]any {
	b := map[string]any{"name": a.Name}
	setOpt(b, "description", a.Description, prev, "")
	return b
}

// Create creates the screen.
func (*Screen) Create(ctx context.Context, req infer.CreateRequest[ScreenArgs]) (infer.CreateResponse[ScreenState], error) {
	state := ScreenState{req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[ScreenState]{Output: state}, nil
	}
	var out struct {
		ID int64 `json:"id"`
	}
	if err := client(ctx).Do(ctx, http.MethodPost, "/screens", nil, screenBody(req.Inputs, nil), &out); err != nil {
		return infer.CreateResponse[ScreenState]{}, err
	}
	return infer.CreateResponse[ScreenState]{ID: strconv.FormatInt(out.ID, 10), Output: state}, nil
}

// Read refreshes the screen.
func (*Screen) Read(ctx context.Context, req infer.ReadRequest[ScreenArgs, ScreenState]) (infer.ReadResponse[ScreenArgs, ScreenState], error) {
	var out struct {
		Values []struct {
			ID          int64  `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"values"`
	}
	if err := client(ctx).Do(ctx, http.MethodGet, "/screens", url.Values{"id": {req.ID}}, nil, &out); err != nil {
		if isGone(err) {
			return infer.ReadResponse[ScreenArgs, ScreenState]{}, nil
		}
		return infer.ReadResponse[ScreenArgs, ScreenState]{}, err
	}
	for _, s := range out.Values {
		if strconv.FormatInt(s.ID, 10) == req.ID {
			args := ScreenArgs{Name: s.Name, Description: refreshed(req.State.Description, s.Description)}
			return infer.ReadResponse[ScreenArgs, ScreenState]{ID: req.ID, Inputs: args, State: ScreenState{args}}, nil
		}
	}
	return infer.ReadResponse[ScreenArgs, ScreenState]{}, nil
}

// Update changes the screen.
func (*Screen) Update(ctx context.Context, req infer.UpdateRequest[ScreenArgs, ScreenState]) (infer.UpdateResponse[ScreenState], error) {
	state := ScreenState{req.Inputs}
	if req.DryRun {
		return infer.UpdateResponse[ScreenState]{Output: state}, nil
	}
	err := client(ctx).Do(ctx, http.MethodPut, "/screens/"+url.PathEscape(req.ID), nil, screenBody(req.Inputs, req.State.Description), nil)
	return infer.UpdateResponse[ScreenState]{Output: state}, err
}

// Delete removes the screen.
func (*Screen) Delete(ctx context.Context, req infer.DeleteRequest[ScreenState]) (infer.DeleteResponse, error) {
	err := client(ctx).Do(ctx, http.MethodDelete, "/screens/"+url.PathEscape(req.ID), nil, nil, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

// ---------------------------------------------------------------------------
// ScreenTab

// ScreenTab manages one tab of a screen. Its id is "<screenId>/<tabId>".
type ScreenTab struct{}

// ScreenTabArgs are the inputs of a ScreenTab.
type ScreenTabArgs struct {
	ScreenID string `pulumi:"screenId" provider:"replaceOnChanges"`
	Name     string `pulumi:"name"`
}

// ScreenTabState is the state of a ScreenTab.
type ScreenTabState struct {
	ScreenTabArgs
	TabID string `pulumi:"tabId"`
}

// Annotate documents the resource.
func (r *ScreenTab) Annotate(a infer.Annotator) {
	a.SetToken("index", "ScreenTab")
	a.Describe(r, "A tab on a screen (REST API v3 `/screens/{screenId}/tabs`). Import with id `<screenId>/<tabId>`.")
}

func splitTabID(id string) (string, string, error) {
	screen, tab, ok := strings.Cut(id, "/")
	if !ok || screen == "" || tab == "" {
		return "", "", fmt.Errorf("screen tab id %q must be <screenId>/<tabId>", id)
	}
	return screen, tab, nil
}

// Create creates the tab.
func (*ScreenTab) Create(ctx context.Context, req infer.CreateRequest[ScreenTabArgs]) (infer.CreateResponse[ScreenTabState], error) {
	state := ScreenTabState{ScreenTabArgs: req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[ScreenTabState]{Output: state}, nil
	}
	var out struct {
		ID int64 `json:"id"`
	}
	path := "/screens/" + url.PathEscape(req.Inputs.ScreenID) + "/tabs"
	if err := client(ctx).Do(ctx, http.MethodPost, path, nil, map[string]string{"name": req.Inputs.Name}, &out); err != nil {
		return infer.CreateResponse[ScreenTabState]{}, err
	}
	state.TabID = strconv.FormatInt(out.ID, 10)
	return infer.CreateResponse[ScreenTabState]{ID: req.Inputs.ScreenID + "/" + state.TabID, Output: state}, nil
}

// Read refreshes the tab.
func (*ScreenTab) Read(ctx context.Context, req infer.ReadRequest[ScreenTabArgs, ScreenTabState]) (infer.ReadResponse[ScreenTabArgs, ScreenTabState], error) {
	screenID, tabID, err := splitTabID(req.ID)
	if err != nil {
		return infer.ReadResponse[ScreenTabArgs, ScreenTabState]{}, err
	}
	var out []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if err := client(ctx).Do(ctx, http.MethodGet, "/screens/"+url.PathEscape(screenID)+"/tabs", nil, nil, &out); err != nil {
		if isGone(err) {
			return infer.ReadResponse[ScreenTabArgs, ScreenTabState]{}, nil
		}
		return infer.ReadResponse[ScreenTabArgs, ScreenTabState]{}, err
	}
	for _, t := range out {
		if strconv.FormatInt(t.ID, 10) == tabID {
			args := ScreenTabArgs{ScreenID: screenID, Name: t.Name}
			return infer.ReadResponse[ScreenTabArgs, ScreenTabState]{
				ID: req.ID, Inputs: args, State: ScreenTabState{ScreenTabArgs: args, TabID: tabID},
			}, nil
		}
	}
	return infer.ReadResponse[ScreenTabArgs, ScreenTabState]{}, nil
}

// Update renames the tab.
func (*ScreenTab) Update(ctx context.Context, req infer.UpdateRequest[ScreenTabArgs, ScreenTabState]) (infer.UpdateResponse[ScreenTabState], error) {
	state := ScreenTabState{ScreenTabArgs: req.Inputs, TabID: req.State.TabID}
	if req.DryRun {
		return infer.UpdateResponse[ScreenTabState]{Output: state}, nil
	}
	screenID, tabID, err := splitTabID(req.ID)
	if err != nil {
		return infer.UpdateResponse[ScreenTabState]{}, err
	}
	path := "/screens/" + url.PathEscape(screenID) + "/tabs/" + url.PathEscape(tabID)
	err = client(ctx).Do(ctx, http.MethodPut, path, nil, map[string]string{"name": req.Inputs.Name}, nil)
	return infer.UpdateResponse[ScreenTabState]{Output: state}, err
}

// Delete removes the tab.
func (*ScreenTab) Delete(ctx context.Context, req infer.DeleteRequest[ScreenTabState]) (infer.DeleteResponse, error) {
	screenID, tabID, err := splitTabID(req.ID)
	if err != nil {
		return infer.DeleteResponse{}, err
	}
	err = client(ctx).Do(ctx, http.MethodDelete, "/screens/"+url.PathEscape(screenID)+"/tabs/"+url.PathEscape(tabID), nil, nil, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

// ---------------------------------------------------------------------------
// CustomField

// CustomField manages a custom field. Contexts and options are not managed yet.
type CustomField struct{}

// CustomFieldArgs are the inputs of a CustomField.
type CustomFieldArgs struct {
	Name        string  `pulumi:"name"`
	Type        string  `pulumi:"type" provider:"replaceOnChanges"`
	SearcherKey *string `pulumi:"searcherKey,optional"`
	Description *string `pulumi:"description,optional"`
}

// CustomFieldState is the state of a CustomField.
type CustomFieldState struct {
	CustomFieldArgs
}

// Annotate documents the resource.
func (r *CustomField) Annotate(a infer.Annotator) {
	a.SetToken("index", "CustomField")
	a.Describe(r, "A custom field (REST API v3 `/field`). The id looks like customfield_10050. Delete moves the field to the trash, where Jira keeps it for 60 days.")
}

// Annotate documents the inputs.
func (a *CustomFieldArgs) Annotate(an infer.Annotator) {
	an.Describe(&a.Type, "Field type key, for example com.atlassian.jira.plugin.system.customfieldtypes:select. Changing it replaces the field.")
	an.Describe(&a.SearcherKey, "Searcher key matching the type, for example com.atlassian.jira.plugin.system.customfieldtypes:multiselectsearcher.")
}

// Create creates the field.
func (*CustomField) Create(ctx context.Context, req infer.CreateRequest[CustomFieldArgs]) (infer.CreateResponse[CustomFieldState], error) {
	state := CustomFieldState{req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[CustomFieldState]{Output: state}, nil
	}
	body := map[string]any{"name": req.Inputs.Name, "type": req.Inputs.Type}
	if req.Inputs.SearcherKey != nil {
		body["searcherKey"] = *req.Inputs.SearcherKey
	}
	if req.Inputs.Description != nil {
		body["description"] = *req.Inputs.Description
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := client(ctx).Do(ctx, http.MethodPost, "/field", nil, body, &out); err != nil {
		return infer.CreateResponse[CustomFieldState]{}, err
	}
	return infer.CreateResponse[CustomFieldState]{ID: out.ID, Output: state}, nil
}

// Read refreshes the field.
func (*CustomField) Read(ctx context.Context, req infer.ReadRequest[CustomFieldArgs, CustomFieldState]) (infer.ReadResponse[CustomFieldArgs, CustomFieldState], error) {
	var out struct {
		Values []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
			SearcherKey string `json:"searcherKey"`
			Schema      struct {
				Custom string `json:"custom"`
			} `json:"schema"`
		} `json:"values"`
	}
	q := url.Values{"id": {req.ID}, "type": {"custom"}, "expand": {"searcherKey"}}
	if err := client(ctx).Do(ctx, http.MethodGet, "/field/search", q, nil, &out); err != nil {
		if isGone(err) {
			return infer.ReadResponse[CustomFieldArgs, CustomFieldState]{}, nil
		}
		return infer.ReadResponse[CustomFieldArgs, CustomFieldState]{}, err
	}
	for _, f := range out.Values {
		if f.ID != req.ID {
			continue
		}
		prev := req.State.CustomFieldArgs
		args := CustomFieldArgs{
			Name:        f.Name,
			Type:        f.Schema.Custom,
			SearcherKey: refreshed(prev.SearcherKey, f.SearcherKey),
			Description: refreshed(prev.Description, f.Description),
		}
		return infer.ReadResponse[CustomFieldArgs, CustomFieldState]{ID: req.ID, Inputs: args, State: CustomFieldState{args}}, nil
	}
	return infer.ReadResponse[CustomFieldArgs, CustomFieldState]{}, nil
}

// Update changes name, description or searcher.
func (*CustomField) Update(ctx context.Context, req infer.UpdateRequest[CustomFieldArgs, CustomFieldState]) (infer.UpdateResponse[CustomFieldState], error) {
	state := CustomFieldState{req.Inputs}
	if req.DryRun {
		return infer.UpdateResponse[CustomFieldState]{Output: state}, nil
	}
	body := map[string]any{"name": req.Inputs.Name}
	setOpt(body, "searcherKey", req.Inputs.SearcherKey, req.State.SearcherKey, nil)
	setOpt(body, "description", req.Inputs.Description, req.State.Description, "")
	err := client(ctx).Do(ctx, http.MethodPut, "/field/"+url.PathEscape(req.ID), nil, body, nil)
	return infer.UpdateResponse[CustomFieldState]{Output: state}, err
}

// Delete moves the field to the trash.
func (*CustomField) Delete(ctx context.Context, req infer.DeleteRequest[CustomFieldState]) (infer.DeleteResponse, error) {
	err := client(ctx).Do(ctx, http.MethodPost, "/field/"+url.PathEscape(req.ID)+"/trash", nil, nil, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

// ---------------------------------------------------------------------------
// Filter

// Filter manages a saved JQL filter owned by the API token's account. Sharing is not managed yet.
type Filter struct{}

// FilterArgs are the inputs of a Filter.
type FilterArgs struct {
	Name        string  `pulumi:"name"`
	JQL         string  `pulumi:"jql"`
	Description *string `pulumi:"description,optional"`
	Favourite   *bool   `pulumi:"favourite,optional"`
}

// FilterState is the state of a Filter.
type FilterState struct {
	FilterArgs
}

// Annotate documents the resource.
func (r *Filter) Annotate(a infer.Annotator) {
	a.SetToken("index", "Filter")
	a.Describe(r, "A saved filter (REST API v3 `/filter`), owned by the account behind the API token.")
}

func filterBody(a FilterArgs, prev *string) map[string]any {
	b := map[string]any{"name": a.Name, "jql": a.JQL}
	setOpt(b, "description", a.Description, prev, "")
	return b
}

// Create creates the filter.
func (*Filter) Create(ctx context.Context, req infer.CreateRequest[FilterArgs]) (infer.CreateResponse[FilterState], error) {
	state := FilterState{req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[FilterState]{Output: state}, nil
	}
	var out struct {
		ID string `json:"id"`
	}
	body := filterBody(req.Inputs, nil)
	if req.Inputs.Favourite != nil {
		body["favourite"] = *req.Inputs.Favourite
	}
	if err := client(ctx).Do(ctx, http.MethodPost, "/filter", nil, body, &out); err != nil {
		return infer.CreateResponse[FilterState]{}, err
	}
	return infer.CreateResponse[FilterState]{ID: out.ID, Output: state}, nil
}

// Read refreshes the filter. Jira answers 404 for a filter that no longer exists.
func (*Filter) Read(ctx context.Context, req infer.ReadRequest[FilterArgs, FilterState]) (infer.ReadResponse[FilterArgs, FilterState], error) {
	var out struct {
		Name        string `json:"name"`
		JQL         string `json:"jql"`
		Description string `json:"description"`
		Favourite   bool   `json:"favourite"`
	}
	if err := client(ctx).Do(ctx, http.MethodGet, "/filter/"+url.PathEscape(req.ID), nil, nil, &out); err != nil {
		if isGone(err) {
			return infer.ReadResponse[FilterArgs, FilterState]{}, nil
		}
		return infer.ReadResponse[FilterArgs, FilterState]{}, err
	}
	prev := req.State.FilterArgs
	args := FilterArgs{
		Name:        out.Name,
		JQL:         out.JQL,
		Description: refreshed(prev.Description, out.Description),
		Favourite:   refreshed(prev.Favourite, out.Favourite),
	}
	return infer.ReadResponse[FilterArgs, FilterState]{ID: req.ID, Inputs: args, State: FilterState{args}}, nil
}

// Update changes the filter. Jira ignores favourite on this call, so a change of it
// goes through the favourite endpoint.
func (*Filter) Update(ctx context.Context, req infer.UpdateRequest[FilterArgs, FilterState]) (infer.UpdateResponse[FilterState], error) {
	state := FilterState{req.Inputs}
	if req.DryRun {
		return infer.UpdateResponse[FilterState]{Output: state}, nil
	}
	c := client(ctx)
	path := "/filter/" + url.PathEscape(req.ID)
	if err := c.Do(ctx, http.MethodPut, path, nil, filterBody(req.Inputs, req.State.Description), nil); err != nil {
		return infer.UpdateResponse[FilterState]{}, err
	}
	was := req.State.Favourite != nil && *req.State.Favourite
	now := req.Inputs.Favourite != nil && *req.Inputs.Favourite
	if was != now {
		method := http.MethodDelete
		if now {
			method = http.MethodPut
		}
		if err := c.Do(ctx, method, path+"/favourite", nil, nil, nil); err != nil {
			return infer.UpdateResponse[FilterState]{}, err
		}
	}
	return infer.UpdateResponse[FilterState]{Output: state}, nil
}

// Delete removes the filter. Jira answers 400 both for a filter that is already gone
// and for one a board still uses, so a 400 counts as gone only when a read says 404.
func (*Filter) Delete(ctx context.Context, req infer.DeleteRequest[FilterState]) (infer.DeleteResponse, error) {
	c := client(ctx)
	path := "/filter/" + url.PathEscape(req.ID)
	err := c.Do(ctx, http.MethodDelete, path, nil, nil, nil)
	var apiErr *jira.APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusBadRequest {
		if getErr := c.Do(ctx, http.MethodGet, path, nil, nil, nil); jira.IsNotFound(getErr) {
			return infer.DeleteResponse{}, nil
		}
	}
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}
