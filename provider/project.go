package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/pulumi/pulumi-go-provider/infer"
)

// ---------------------------------------------------------------------------
// ProjectCategory

// ProjectCategory manages a Jira project category.
type ProjectCategory struct{}

// ProjectCategoryArgs are the inputs of a ProjectCategory.
type ProjectCategoryArgs struct {
	Name        string  `pulumi:"name"`
	Description *string `pulumi:"description,optional"`
}

// ProjectCategoryState is the state of a ProjectCategory.
type ProjectCategoryState struct {
	ProjectCategoryArgs
}

// Annotate documents the resource.
func (r *ProjectCategory) Annotate(a infer.Annotator) {
	a.SetToken("index", "ProjectCategory")
	a.Describe(r, "A Jira project category (REST API v3 `/projectCategory`).")
}

type projectCategoryBody struct {
	ID          string  `json:"id,omitempty"`
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
}

// Create creates the category.
func (*ProjectCategory) Create(ctx context.Context, req infer.CreateRequest[ProjectCategoryArgs]) (infer.CreateResponse[ProjectCategoryState], error) {
	state := ProjectCategoryState{req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[ProjectCategoryState]{Output: state}, nil
	}
	var out projectCategoryBody
	body := projectCategoryBody{Name: req.Inputs.Name, Description: req.Inputs.Description}
	if err := client(ctx).Do(ctx, http.MethodPost, "/projectCategory", nil, body, &out); err != nil {
		return infer.CreateResponse[ProjectCategoryState]{}, err
	}
	return infer.CreateResponse[ProjectCategoryState]{ID: out.ID, Output: state}, nil
}

// Read refreshes the category.
func (*ProjectCategory) Read(ctx context.Context, req infer.ReadRequest[ProjectCategoryArgs, ProjectCategoryState]) (infer.ReadResponse[ProjectCategoryArgs, ProjectCategoryState], error) {
	var out struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := client(ctx).Do(ctx, http.MethodGet, "/projectCategory/"+url.PathEscape(req.ID), nil, nil, &out); err != nil {
		if isGone(err) {
			return infer.ReadResponse[ProjectCategoryArgs, ProjectCategoryState]{}, nil
		}
		return infer.ReadResponse[ProjectCategoryArgs, ProjectCategoryState]{}, err
	}
	args := ProjectCategoryArgs{Name: out.Name, Description: refreshed(req.State.Description, out.Description)}
	return infer.ReadResponse[ProjectCategoryArgs, ProjectCategoryState]{ID: req.ID, Inputs: args, State: ProjectCategoryState{args}}, nil
}

// Update changes name or description.
func (*ProjectCategory) Update(ctx context.Context, req infer.UpdateRequest[ProjectCategoryArgs, ProjectCategoryState]) (infer.UpdateResponse[ProjectCategoryState], error) {
	state := ProjectCategoryState{req.Inputs}
	if req.DryRun {
		return infer.UpdateResponse[ProjectCategoryState]{Output: state}, nil
	}
	body := projectCategoryBody{Name: req.Inputs.Name, Description: req.Inputs.Description}
	err := client(ctx).Do(ctx, http.MethodPut, "/projectCategory/"+url.PathEscape(req.ID), nil, body, nil)
	return infer.UpdateResponse[ProjectCategoryState]{Output: state}, err
}

// Delete removes the category.
func (*ProjectCategory) Delete(ctx context.Context, req infer.DeleteRequest[ProjectCategoryState]) (infer.DeleteResponse, error) {
	err := client(ctx).Do(ctx, http.MethodDelete, "/projectCategory/"+url.PathEscape(req.ID), nil, nil, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

// ---------------------------------------------------------------------------
// Project

// Project manages a Jira project.
type Project struct{}

// ProjectArgs are the inputs of a Project.
type ProjectArgs struct {
	Key                string  `pulumi:"key"`
	Name               string  `pulumi:"name"`
	ProjectTypeKey     string  `pulumi:"projectTypeKey" provider:"replaceOnChanges"`
	ProjectTemplateKey *string `pulumi:"projectTemplateKey,optional" provider:"replaceOnChanges"`
	LeadAccountID      string  `pulumi:"leadAccountId"`
	Description        *string `pulumi:"description,optional"`
	URL                *string `pulumi:"url,optional"`
	AssigneeType       *string `pulumi:"assigneeType,optional"`
	CategoryID         *string `pulumi:"categoryId,optional"`
	EnableUndo         *bool   `pulumi:"enableUndo,optional"`
}

// ProjectState is the state of a Project.
type ProjectState struct {
	ProjectArgs
}

// Annotate documents the resource.
func (r *Project) Annotate(a infer.Annotator) {
	a.SetToken("index", "Project")
	a.Describe(r, "A Jira project (REST API v3 `/project`). The resource id is the numeric project id.")
}

// Annotate documents the inputs.
func (a *ProjectArgs) Annotate(an infer.Annotator) {
	an.Describe(&a.ProjectTypeKey, "software, service_desk, business or customer_service. Changing it replaces the project.")
	an.Describe(&a.ProjectTemplateKey, "Built-in template key, only used at creation. Changing it replaces the project.")
	an.Describe(&a.AssigneeType, "PROJECT_LEAD or UNASSIGNED.")
	an.Describe(&a.CategoryID, "Id of a ProjectCategory.")
	an.Describe(&a.EnableUndo, "On delete, move the project to the trash (default true) instead of deleting it permanently.")
}

func (a ProjectArgs) body(create bool) map[string]any {
	b := map[string]any{"key": a.Key, "name": a.Name, "leadAccountId": a.LeadAccountID}
	if create {
		b["projectTypeKey"] = a.ProjectTypeKey
		if a.ProjectTemplateKey != nil {
			b["projectTemplateKey"] = *a.ProjectTemplateKey
		}
	}
	if a.Description != nil {
		b["description"] = *a.Description
	}
	if a.URL != nil {
		b["url"] = *a.URL
	}
	if a.AssigneeType != nil {
		b["assigneeType"] = *a.AssigneeType
	}
	if a.CategoryID != nil {
		if id, err := strconv.ParseInt(*a.CategoryID, 10, 64); err == nil {
			b["categoryId"] = id
		}
	}
	return b
}

// Create creates the project.
func (*Project) Create(ctx context.Context, req infer.CreateRequest[ProjectArgs]) (infer.CreateResponse[ProjectState], error) {
	state := ProjectState{req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[ProjectState]{Output: state}, nil
	}
	var out struct {
		ID int64 `json:"id"`
	}
	if err := client(ctx).Do(ctx, http.MethodPost, "/project", nil, req.Inputs.body(true), &out); err != nil {
		return infer.CreateResponse[ProjectState]{}, err
	}
	return infer.CreateResponse[ProjectState]{ID: strconv.FormatInt(out.ID, 10), Output: state}, nil
}

// Read refreshes the project.
func (*Project) Read(ctx context.Context, req infer.ReadRequest[ProjectArgs, ProjectState]) (infer.ReadResponse[ProjectArgs, ProjectState], error) {
	var out struct {
		Key             string `json:"key"`
		Name            string `json:"name"`
		ProjectTypeKey  string `json:"projectTypeKey"`
		Description     string `json:"description"`
		URL             string `json:"url"`
		AssigneeType    string `json:"assigneeType"`
		Lead            *user  `json:"lead"`
		ProjectCategory *struct {
			ID string `json:"id"`
		} `json:"projectCategory"`
	}
	q := url.Values{"expand": {"description,lead,url"}}
	if err := client(ctx).Do(ctx, http.MethodGet, "/project/"+url.PathEscape(req.ID), q, nil, &out); err != nil {
		if isGone(err) {
			return infer.ReadResponse[ProjectArgs, ProjectState]{}, nil
		}
		return infer.ReadResponse[ProjectArgs, ProjectState]{}, err
	}
	category := ""
	if out.ProjectCategory != nil {
		category = out.ProjectCategory.ID
	}
	prev := req.State.ProjectArgs
	args := ProjectArgs{
		Key:                out.Key,
		Name:               out.Name,
		ProjectTypeKey:     out.ProjectTypeKey,
		ProjectTemplateKey: prev.ProjectTemplateKey,
		LeadAccountID:      accountID(out.Lead),
		Description:        refreshed(prev.Description, out.Description),
		URL:                refreshed(prev.URL, out.URL),
		AssigneeType:       prev.AssigneeType,
		CategoryID:         refreshed(prev.CategoryID, category),
		EnableUndo:         prev.EnableUndo,
	}
	if prev.AssigneeType != nil {
		args.AssigneeType = &out.AssigneeType
	}
	return infer.ReadResponse[ProjectArgs, ProjectState]{ID: req.ID, Inputs: args, State: ProjectState{args}}, nil
}

// Update changes the project in place.
func (*Project) Update(ctx context.Context, req infer.UpdateRequest[ProjectArgs, ProjectState]) (infer.UpdateResponse[ProjectState], error) {
	state := ProjectState{req.Inputs}
	if req.DryRun {
		return infer.UpdateResponse[ProjectState]{Output: state}, nil
	}
	err := client(ctx).Do(ctx, http.MethodPut, "/project/"+url.PathEscape(req.ID), nil, req.Inputs.body(false), nil)
	return infer.UpdateResponse[ProjectState]{Output: state}, err
}

// Delete moves the project to the trash, or deletes it when enableUndo is false.
func (*Project) Delete(ctx context.Context, req infer.DeleteRequest[ProjectState]) (infer.DeleteResponse, error) {
	undo := req.State.EnableUndo == nil || *req.State.EnableUndo
	q := url.Values{"enableUndo": {strconv.FormatBool(undo)}}
	err := client(ctx).Do(ctx, http.MethodDelete, "/project/"+url.PathEscape(req.ID), q, nil, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

// ---------------------------------------------------------------------------
// Component

// Component manages a project component.
type Component struct{}

// ComponentArgs are the inputs of a Component.
type ComponentArgs struct {
	Project       string  `pulumi:"project" provider:"replaceOnChanges"`
	Name          string  `pulumi:"name"`
	Description   *string `pulumi:"description,optional"`
	LeadAccountID *string `pulumi:"leadAccountId,optional"`
	AssigneeType  *string `pulumi:"assigneeType,optional"`
}

// ComponentState is the state of a Component.
type ComponentState struct {
	ComponentArgs
}

// Annotate documents the resource.
func (r *Component) Annotate(a infer.Annotator) {
	a.SetToken("index", "Component")
	a.Describe(r, "A project component (REST API v3 `/component`).")
}

// Annotate documents the inputs.
func (a *ComponentArgs) Annotate(an infer.Annotator) {
	an.Describe(&a.Project, "Key of the project. Changing it replaces the component.")
	an.Describe(&a.AssigneeType, "PROJECT_DEFAULT, COMPONENT_LEAD, PROJECT_LEAD or UNASSIGNED.")
}

type componentBody struct {
	ID            string  `json:"id,omitempty"`
	Project       string  `json:"project,omitempty"`
	Name          string  `json:"name"`
	Description   *string `json:"description,omitempty"`
	LeadAccountID *string `json:"leadAccountId,omitempty"`
	AssigneeType  *string `json:"assigneeType,omitempty"`
}

func (a ComponentArgs) body() componentBody {
	return componentBody{Project: a.Project, Name: a.Name, Description: a.Description, LeadAccountID: a.LeadAccountID, AssigneeType: a.AssigneeType}
}

// Create creates the component.
func (*Component) Create(ctx context.Context, req infer.CreateRequest[ComponentArgs]) (infer.CreateResponse[ComponentState], error) {
	state := ComponentState{req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[ComponentState]{Output: state}, nil
	}
	var out componentBody
	if err := client(ctx).Do(ctx, http.MethodPost, "/component", nil, req.Inputs.body(), &out); err != nil {
		return infer.CreateResponse[ComponentState]{}, err
	}
	return infer.CreateResponse[ComponentState]{ID: out.ID, Output: state}, nil
}

// Read refreshes the component.
func (*Component) Read(ctx context.Context, req infer.ReadRequest[ComponentArgs, ComponentState]) (infer.ReadResponse[ComponentArgs, ComponentState], error) {
	var out struct {
		Project      string `json:"project"`
		Name         string `json:"name"`
		Description  string `json:"description"`
		AssigneeType string `json:"assigneeType"`
		Lead         *user  `json:"lead"`
	}
	if err := client(ctx).Do(ctx, http.MethodGet, "/component/"+url.PathEscape(req.ID), nil, nil, &out); err != nil {
		if isGone(err) {
			return infer.ReadResponse[ComponentArgs, ComponentState]{}, nil
		}
		return infer.ReadResponse[ComponentArgs, ComponentState]{}, err
	}
	prev := req.State.ComponentArgs
	args := ComponentArgs{
		Project:       out.Project,
		Name:          out.Name,
		Description:   refreshed(prev.Description, out.Description),
		LeadAccountID: refreshed(prev.LeadAccountID, accountID(out.Lead)),
		AssigneeType:  prev.AssigneeType,
	}
	if prev.AssigneeType != nil {
		args.AssigneeType = &out.AssigneeType
	}
	return infer.ReadResponse[ComponentArgs, ComponentState]{ID: req.ID, Inputs: args, State: ComponentState{args}}, nil
}

// Update changes the component.
func (*Component) Update(ctx context.Context, req infer.UpdateRequest[ComponentArgs, ComponentState]) (infer.UpdateResponse[ComponentState], error) {
	state := ComponentState{req.Inputs}
	if req.DryRun {
		return infer.UpdateResponse[ComponentState]{Output: state}, nil
	}
	body := req.Inputs.body()
	body.Project = ""
	err := client(ctx).Do(ctx, http.MethodPut, "/component/"+url.PathEscape(req.ID), nil, body, nil)
	return infer.UpdateResponse[ComponentState]{Output: state}, err
}

// Delete removes the component.
func (*Component) Delete(ctx context.Context, req infer.DeleteRequest[ComponentState]) (infer.DeleteResponse, error) {
	err := client(ctx).Do(ctx, http.MethodDelete, "/component/"+url.PathEscape(req.ID), nil, nil, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

// ---------------------------------------------------------------------------
// ProjectVersion

// ProjectVersion manages a project version (release).
type ProjectVersion struct{}

// ProjectVersionArgs are the inputs of a ProjectVersion.
type ProjectVersionArgs struct {
	ProjectID   string  `pulumi:"projectId" provider:"replaceOnChanges"`
	Name        string  `pulumi:"name"`
	Description *string `pulumi:"description,optional"`
	StartDate   *string `pulumi:"startDate,optional"`
	ReleaseDate *string `pulumi:"releaseDate,optional"`
	Released    *bool   `pulumi:"released,optional"`
	Archived    *bool   `pulumi:"archived,optional"`
}

// ProjectVersionState is the state of a ProjectVersion.
type ProjectVersionState struct {
	ProjectVersionArgs
}

// Annotate documents the resource.
func (r *ProjectVersion) Annotate(a infer.Annotator) {
	a.SetToken("index", "ProjectVersion")
	a.Describe(r, "A project version (REST API v3 `/version`). Delete uses `removeAndSwap` without moving issues.")
}

// Annotate documents the inputs.
func (a *ProjectVersionArgs) Annotate(an infer.Annotator) {
	an.Describe(&a.ProjectID, "Numeric id of the project. Changing it replaces the version.")
	an.Describe(&a.StartDate, "ISO 8601 date, for example 2027-01-31.")
	an.Describe(&a.ReleaseDate, "ISO 8601 date, for example 2027-02-28.")
}

func (a ProjectVersionArgs) body(create bool) (map[string]any, error) {
	b := map[string]any{"name": a.Name}
	if create {
		id, err := strconv.ParseInt(a.ProjectID, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("projectId %q is not numeric: %w", a.ProjectID, err)
		}
		b["projectId"] = id
	}
	if a.Description != nil {
		b["description"] = *a.Description
	}
	if a.StartDate != nil {
		b["startDate"] = *a.StartDate
	}
	if a.ReleaseDate != nil {
		b["releaseDate"] = *a.ReleaseDate
	}
	if a.Released != nil {
		b["released"] = *a.Released
	}
	if a.Archived != nil {
		b["archived"] = *a.Archived
	}
	return b, nil
}

// Create creates the version.
func (*ProjectVersion) Create(ctx context.Context, req infer.CreateRequest[ProjectVersionArgs]) (infer.CreateResponse[ProjectVersionState], error) {
	state := ProjectVersionState{req.Inputs}
	body, err := req.Inputs.body(true)
	if err != nil || req.DryRun {
		return infer.CreateResponse[ProjectVersionState]{Output: state}, err
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := client(ctx).Do(ctx, http.MethodPost, "/version", nil, body, &out); err != nil {
		return infer.CreateResponse[ProjectVersionState]{}, err
	}
	return infer.CreateResponse[ProjectVersionState]{ID: out.ID, Output: state}, nil
}

// Read refreshes the version.
func (*ProjectVersion) Read(ctx context.Context, req infer.ReadRequest[ProjectVersionArgs, ProjectVersionState]) (infer.ReadResponse[ProjectVersionArgs, ProjectVersionState], error) {
	var out struct {
		ProjectID   int64  `json:"projectId"`
		Name        string `json:"name"`
		Description string `json:"description"`
		StartDate   string `json:"startDate"`
		ReleaseDate string `json:"releaseDate"`
		Released    bool   `json:"released"`
		Archived    bool   `json:"archived"`
	}
	if err := client(ctx).Do(ctx, http.MethodGet, "/version/"+url.PathEscape(req.ID), nil, nil, &out); err != nil {
		if isGone(err) {
			return infer.ReadResponse[ProjectVersionArgs, ProjectVersionState]{}, nil
		}
		return infer.ReadResponse[ProjectVersionArgs, ProjectVersionState]{}, err
	}
	prev := req.State.ProjectVersionArgs
	args := ProjectVersionArgs{
		ProjectID:   strconv.FormatInt(out.ProjectID, 10),
		Name:        out.Name,
		Description: refreshed(prev.Description, out.Description),
		StartDate:   refreshed(prev.StartDate, out.StartDate),
		ReleaseDate: refreshed(prev.ReleaseDate, out.ReleaseDate),
		Released:    refreshed(prev.Released, out.Released),
		Archived:    refreshed(prev.Archived, out.Archived),
	}
	return infer.ReadResponse[ProjectVersionArgs, ProjectVersionState]{ID: req.ID, Inputs: args, State: ProjectVersionState{args}}, nil
}

// Update changes the version.
func (*ProjectVersion) Update(ctx context.Context, req infer.UpdateRequest[ProjectVersionArgs, ProjectVersionState]) (infer.UpdateResponse[ProjectVersionState], error) {
	state := ProjectVersionState{req.Inputs}
	body, err := req.Inputs.body(false)
	if err != nil || req.DryRun {
		return infer.UpdateResponse[ProjectVersionState]{Output: state}, err
	}
	err = client(ctx).Do(ctx, http.MethodPut, "/version/"+url.PathEscape(req.ID), nil, body, nil)
	return infer.UpdateResponse[ProjectVersionState]{Output: state}, err
}

// Delete removes the version without moving its issues (the non-deprecated removeAndSwap call).
func (*ProjectVersion) Delete(ctx context.Context, req infer.DeleteRequest[ProjectVersionState]) (infer.DeleteResponse, error) {
	err := client(ctx).Do(ctx, http.MethodPost, "/version/"+url.PathEscape(req.ID)+"/removeAndSwap", nil, map[string]any{}, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}
