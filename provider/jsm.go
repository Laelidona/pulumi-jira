package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/pulumi/pulumi-go-provider/infer"

	"github.com/Laelidona/pulumi-jira/internal/jira"
)

// Jira Service Management resources. Only what Atlassian's public API can write is here:
// queues, SLAs, portal settings and request type groups have no write API.

func serviceDeskAPI(ctx context.Context) string {
	return client(ctx).BaseURL + "/rest/servicedeskapi"
}

func splitPair(id, what string) (string, string, error) {
	a, b, ok := strings.Cut(id, "/")
	if !ok || a == "" || b == "" {
		return "", "", fmt.Errorf("%s id %q must be <a>/<b>", what, id)
	}
	return a, b, nil
}

// ---------------------------------------------------------------------------
// ServiceDeskOrganization

// ServiceDeskOrganization manages a JSM customer organization.
type ServiceDeskOrganization struct{}

// ServiceDeskOrganizationArgs are the inputs of a ServiceDeskOrganization.
type ServiceDeskOrganizationArgs struct {
	Name string `pulumi:"name" provider:"replaceOnChanges"`
}

// ServiceDeskOrganizationState is the state of a ServiceDeskOrganization.
type ServiceDeskOrganizationState struct {
	ServiceDeskOrganizationArgs
}

// Annotate documents the resource.
func (r *ServiceDeskOrganization) Annotate(a infer.Annotator) {
	a.SetToken("index", "ServiceDeskOrganization")
	a.Describe(r, "A Jira Service Management customer organization (`/rest/servicedeskapi/organization`). The API cannot rename organizations, so a name change replaces it (members are not carried over). Members are not managed.")
}

// Create creates the organization.
func (*ServiceDeskOrganization) Create(ctx context.Context, req infer.CreateRequest[ServiceDeskOrganizationArgs]) (infer.CreateResponse[ServiceDeskOrganizationState], error) {
	state := ServiceDeskOrganizationState{req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[ServiceDeskOrganizationState]{Output: state}, nil
	}
	var out struct {
		ID string `json:"id"`
	}
	err := client(ctx).Call(ctx, jira.Request{
		Base: serviceDeskAPI(ctx), Method: http.MethodPost, Path: "/organization",
		Body: map[string]string{"name": req.Inputs.Name},
	}, &out)
	if err != nil {
		return infer.CreateResponse[ServiceDeskOrganizationState]{}, err
	}
	return infer.CreateResponse[ServiceDeskOrganizationState]{ID: out.ID, Output: state}, nil
}

// Read refreshes the organization.
func (*ServiceDeskOrganization) Read(ctx context.Context, req infer.ReadRequest[ServiceDeskOrganizationArgs, ServiceDeskOrganizationState]) (infer.ReadResponse[ServiceDeskOrganizationArgs, ServiceDeskOrganizationState], error) {
	var out struct {
		Name string `json:"name"`
	}
	err := client(ctx).Call(ctx, jira.Request{Base: serviceDeskAPI(ctx), Method: http.MethodGet, Path: "/organization/" + url.PathEscape(req.ID)}, &out)
	if err != nil {
		if isGone(err) {
			return infer.ReadResponse[ServiceDeskOrganizationArgs, ServiceDeskOrganizationState]{}, nil
		}
		return infer.ReadResponse[ServiceDeskOrganizationArgs, ServiceDeskOrganizationState]{}, err
	}
	args := ServiceDeskOrganizationArgs{Name: out.Name}
	return infer.ReadResponse[ServiceDeskOrganizationArgs, ServiceDeskOrganizationState]{ID: req.ID, Inputs: args, State: ServiceDeskOrganizationState{args}}, nil
}

// Delete removes the organization.
func (*ServiceDeskOrganization) Delete(ctx context.Context, req infer.DeleteRequest[ServiceDeskOrganizationState]) (infer.DeleteResponse, error) {
	err := client(ctx).Call(ctx, jira.Request{Base: serviceDeskAPI(ctx), Method: http.MethodDelete, Path: "/organization/" + url.PathEscape(req.ID)}, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

// ---------------------------------------------------------------------------
// ServiceDeskOrganizationLink

// ServiceDeskOrganizationLink gives an organization access to a service desk.
type ServiceDeskOrganizationLink struct{}

// ServiceDeskOrganizationLinkArgs are the inputs of a ServiceDeskOrganizationLink.
type ServiceDeskOrganizationLinkArgs struct {
	ServiceDeskID  string `pulumi:"serviceDeskId" provider:"replaceOnChanges"`
	OrganizationID string `pulumi:"organizationId" provider:"replaceOnChanges"`
}

// ServiceDeskOrganizationLinkState is the state of a ServiceDeskOrganizationLink.
type ServiceDeskOrganizationLinkState struct {
	ServiceDeskOrganizationLinkArgs
}

// Annotate documents the resource.
func (r *ServiceDeskOrganizationLink) Annotate(a infer.Annotator) {
	a.SetToken("index", "ServiceDeskOrganizationLink")
	a.Describe(r, "Adds an organization to a service desk (`/rest/servicedeskapi/servicedesk/{id}/organization`). Import with id `<serviceDeskId>/<organizationId>`.")
}

func (a ServiceDeskOrganizationLinkArgs) body() (map[string]any, error) {
	id, err := strconv.ParseInt(a.OrganizationID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("organizationId %q is not numeric", a.OrganizationID)
	}
	return map[string]any{"organizationId": id}, nil
}

// Create links the organization.
func (*ServiceDeskOrganizationLink) Create(ctx context.Context, req infer.CreateRequest[ServiceDeskOrganizationLinkArgs]) (infer.CreateResponse[ServiceDeskOrganizationLinkState], error) {
	state := ServiceDeskOrganizationLinkState{req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[ServiceDeskOrganizationLinkState]{Output: state}, nil
	}
	body, err := req.Inputs.body()
	if err != nil {
		return infer.CreateResponse[ServiceDeskOrganizationLinkState]{}, err
	}
	err = client(ctx).Call(ctx, jira.Request{
		Base: serviceDeskAPI(ctx), Method: http.MethodPost,
		Path: "/servicedesk/" + url.PathEscape(req.Inputs.ServiceDeskID) + "/organization", Body: body,
	}, nil)
	if err != nil {
		return infer.CreateResponse[ServiceDeskOrganizationLinkState]{}, err
	}
	return infer.CreateResponse[ServiceDeskOrganizationLinkState]{ID: req.Inputs.ServiceDeskID + "/" + req.Inputs.OrganizationID, Output: state}, nil
}

// Read checks that the organization is still linked.
func (*ServiceDeskOrganizationLink) Read(ctx context.Context, req infer.ReadRequest[ServiceDeskOrganizationLinkArgs, ServiceDeskOrganizationLinkState]) (infer.ReadResponse[ServiceDeskOrganizationLinkArgs, ServiceDeskOrganizationLinkState], error) {
	deskID, orgID, err := splitPair(req.ID, "organization link")
	if err != nil {
		return infer.ReadResponse[ServiceDeskOrganizationLinkArgs, ServiceDeskOrganizationLinkState]{}, err
	}
	c := client(ctx)
	for start := 0; ; {
		var page struct {
			Values []struct {
				ID string `json:"id"`
			} `json:"values"`
			IsLastPage bool `json:"isLastPage"`
		}
		err := c.Call(ctx, jira.Request{
			Base: serviceDeskAPI(ctx), Method: http.MethodGet, Path: "/servicedesk/" + url.PathEscape(deskID) + "/organization",
			Query: url.Values{"start": {strconv.Itoa(start)}, "limit": {"50"}},
		}, &page)
		if err != nil {
			if isGone(err) {
				return infer.ReadResponse[ServiceDeskOrganizationLinkArgs, ServiceDeskOrganizationLinkState]{}, nil
			}
			return infer.ReadResponse[ServiceDeskOrganizationLinkArgs, ServiceDeskOrganizationLinkState]{}, err
		}
		for _, o := range page.Values {
			if o.ID == orgID {
				args := ServiceDeskOrganizationLinkArgs{ServiceDeskID: deskID, OrganizationID: orgID}
				return infer.ReadResponse[ServiceDeskOrganizationLinkArgs, ServiceDeskOrganizationLinkState]{ID: req.ID, Inputs: args, State: ServiceDeskOrganizationLinkState{args}}, nil
			}
		}
		if page.IsLastPage || len(page.Values) == 0 {
			return infer.ReadResponse[ServiceDeskOrganizationLinkArgs, ServiceDeskOrganizationLinkState]{}, nil
		}
		start += len(page.Values)
	}
}

// Delete unlinks the organization (Jira answers 204 even when it was not linked).
func (*ServiceDeskOrganizationLink) Delete(ctx context.Context, req infer.DeleteRequest[ServiceDeskOrganizationLinkState]) (infer.DeleteResponse, error) {
	body, err := req.State.body()
	if err != nil {
		return infer.DeleteResponse{}, err
	}
	err = client(ctx).Call(ctx, jira.Request{
		Base: serviceDeskAPI(ctx), Method: http.MethodDelete,
		Path: "/servicedesk/" + url.PathEscape(req.State.ServiceDeskID) + "/organization", Body: body,
	}, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

// ---------------------------------------------------------------------------
// RequestType

// RequestType manages a customer request type on a service desk.
type RequestType struct{}

// RequestTypeArgs are the inputs of a RequestType. Jira has no update call, so every
// change replaces the request type.
type RequestTypeArgs struct {
	ServiceDeskID string  `pulumi:"serviceDeskId" provider:"replaceOnChanges"`
	IssueTypeID   string  `pulumi:"issueTypeId" provider:"replaceOnChanges"`
	Name          string  `pulumi:"name" provider:"replaceOnChanges"`
	Description   *string `pulumi:"description,optional" provider:"replaceOnChanges"`
	HelpText      *string `pulumi:"helpText,optional" provider:"replaceOnChanges"`
}

// RequestTypeState is the state of a RequestType.
type RequestTypeState struct {
	RequestTypeArgs
	RequestTypeID string   `pulumi:"requestTypeId"`
	GroupIDs      []string `pulumi:"groupIds"`
}

// Annotate documents the resource.
func (r *RequestType) Annotate(a infer.Annotator) {
	a.SetToken("index", "RequestType")
	a.Describe(r, "A customer request type (`/rest/servicedeskapi/servicedesk/{id}/requesttype`). "+
		"Create and delete are EXPERIMENTAL in Atlassian's API (sent with X-ExperimentalApi: opt-in) and delete supports company-managed projects only. "+
		"Jira has no update call: any change deletes and recreates the request type, which changes its id and removes it from existing requests. "+
		"A new request type is in no portal group, so customers only see it after an admin adds it to a group in the UI (see groupIds). Import with id `<serviceDeskId>/<requestTypeId>`.")
}

// Annotate documents the state.
func (s *RequestTypeState) Annotate(a infer.Annotator) {
	a.Describe(&s.GroupIDs, "Portal groups the request type is in, as read from Jira. Empty means customers cannot see it yet.")
}

// Create creates the request type.
func (*RequestType) Create(ctx context.Context, req infer.CreateRequest[RequestTypeArgs]) (infer.CreateResponse[RequestTypeState], error) {
	state := RequestTypeState{RequestTypeArgs: req.Inputs, GroupIDs: []string{}}
	if req.DryRun {
		return infer.CreateResponse[RequestTypeState]{Output: state}, nil
	}
	body := map[string]string{"issueTypeId": req.Inputs.IssueTypeID, "name": req.Inputs.Name}
	if req.Inputs.Description != nil {
		body["description"] = *req.Inputs.Description
	}
	if req.Inputs.HelpText != nil {
		body["helpText"] = *req.Inputs.HelpText
	}
	var out struct {
		ID       string   `json:"id"`
		GroupIDs []string `json:"groupIds"`
	}
	err := client(ctx).Call(ctx, jira.Request{
		Base: serviceDeskAPI(ctx), Method: http.MethodPost, Header: jira.ExperimentalOptIn,
		Path: "/servicedesk/" + url.PathEscape(req.Inputs.ServiceDeskID) + "/requesttype", Body: body,
	}, &out)
	if err != nil {
		return infer.CreateResponse[RequestTypeState]{}, err
	}
	state.RequestTypeID = out.ID
	state.GroupIDs = nonNil(out.GroupIDs)
	return infer.CreateResponse[RequestTypeState]{ID: req.Inputs.ServiceDeskID + "/" + out.ID, Output: state}, nil
}

// Read refreshes the request type.
func (*RequestType) Read(ctx context.Context, req infer.ReadRequest[RequestTypeArgs, RequestTypeState]) (infer.ReadResponse[RequestTypeArgs, RequestTypeState], error) {
	deskID, rtID, err := splitPair(req.ID, "request type")
	if err != nil {
		return infer.ReadResponse[RequestTypeArgs, RequestTypeState]{}, err
	}
	var out struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		HelpText    string   `json:"helpText"`
		IssueTypeID string   `json:"issueTypeId"`
		GroupIDs    []string `json:"groupIds"`
	}
	err = client(ctx).Call(ctx, jira.Request{
		Base: serviceDeskAPI(ctx), Method: http.MethodGet,
		Path: "/servicedesk/" + url.PathEscape(deskID) + "/requesttype/" + url.PathEscape(rtID),
	}, &out)
	if err != nil {
		if isGone(err) {
			return infer.ReadResponse[RequestTypeArgs, RequestTypeState]{}, nil
		}
		return infer.ReadResponse[RequestTypeArgs, RequestTypeState]{}, err
	}
	prev := req.State.RequestTypeArgs
	args := RequestTypeArgs{
		ServiceDeskID: deskID,
		IssueTypeID:   out.IssueTypeID,
		Name:          out.Name,
		Description:   refreshed(prev.Description, out.Description),
		HelpText:      refreshed(prev.HelpText, out.HelpText),
	}
	state := RequestTypeState{RequestTypeArgs: args, RequestTypeID: rtID, GroupIDs: nonNil(out.GroupIDs)}
	return infer.ReadResponse[RequestTypeArgs, RequestTypeState]{ID: req.ID, Inputs: args, State: state}, nil
}

// Delete removes the request type.
func (*RequestType) Delete(ctx context.Context, req infer.DeleteRequest[RequestTypeState]) (infer.DeleteResponse, error) {
	deskID, rtID, err := splitPair(req.ID, "request type")
	if err != nil {
		return infer.DeleteResponse{}, err
	}
	err = client(ctx).Call(ctx, jira.Request{
		Base: serviceDeskAPI(ctx), Method: http.MethodDelete, Header: jira.ExperimentalOptIn,
		Path: "/servicedesk/" + url.PathEscape(deskID) + "/requesttype/" + url.PathEscape(rtID),
	}, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

// ---------------------------------------------------------------------------
// FormTemplate

// FormTemplate manages a Jira Forms template in a project.
type FormTemplate struct{}

// FormTemplateArgs are the inputs of a FormTemplate.
type FormTemplateArgs struct {
	Project string  `pulumi:"project"`
	Design  string  `pulumi:"design"`
	Publish *string `pulumi:"publish,optional"`
}

// FormTemplateState is the state of a FormTemplate.
type FormTemplateState struct {
	FormTemplateArgs
	FormID string `pulumi:"formId"`
}

// Annotate documents the resource.
func (r *FormTemplate) Annotate(a infer.Annotator) {
	a.SetToken("index", "FormTemplate")
	a.Describe(r, "A Jira Forms template (Forms REST API `/project/{project}/form`). Import with id `<project>/<formId>`. "+
		"Refresh detects a deleted template but not edits made in the form builder: the design is whatever you declare.")
}

// Annotate documents the inputs.
func (a *FormTemplateArgs) Annotate(an infer.Annotator) {
	an.Describe(&a.Project, "Project key or id. Prefer the id (project.id). Moving the template to another project replaces it; a key rename or switching between the key and the id of the same project does not.")
	an.Describe(&a.Design, "Form design as a JSON string (FormDesignRequest: conditions, layout, questions, sections, settings). Export one from an existing form to start.")
	an.Describe(&a.Publish, "Optional publishing settings as a JSON string (FormPublishing), for example to attach the form to request types on the portal.")
}

func (a FormTemplateArgs) body() (map[string]any, error) {
	var design any
	if err := json.Unmarshal([]byte(a.Design), &design); err != nil {
		return nil, fmt.Errorf("design is not valid JSON: %w", err)
	}
	b := map[string]any{"design": design}
	if a.Publish != nil {
		var publish any
		if err := json.Unmarshal([]byte(*a.Publish), &publish); err != nil {
			return nil, fmt.Errorf("publish is not valid JSON: %w", err)
		}
		b["publish"] = publish
	}
	return b, nil
}

// Create creates the template.
func (*FormTemplate) Create(ctx context.Context, req infer.CreateRequest[FormTemplateArgs]) (infer.CreateResponse[FormTemplateState], error) {
	state := FormTemplateState{FormTemplateArgs: req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[FormTemplateState]{Output: state}, nil
	}
	body, err := req.Inputs.body()
	if err != nil {
		return infer.CreateResponse[FormTemplateState]{}, err
	}
	base, err := formsBase(ctx)
	if err != nil {
		return infer.CreateResponse[FormTemplateState]{}, err
	}
	var out struct {
		ID string `json:"id"`
	}
	err = client(ctx).Call(ctx, jira.Request{Base: base, Method: http.MethodPost, Path: "/project/" + url.PathEscape(req.Inputs.Project) + "/form", Body: body}, &out)
	if err != nil {
		return infer.CreateResponse[FormTemplateState]{}, err
	}
	state.FormID = out.ID
	return infer.CreateResponse[FormTemplateState]{ID: req.Inputs.Project + "/" + out.ID, Output: state}, nil
}

// Read checks that the template still exists.
func (*FormTemplate) Read(ctx context.Context, req infer.ReadRequest[FormTemplateArgs, FormTemplateState]) (infer.ReadResponse[FormTemplateArgs, FormTemplateState], error) {
	project, formID, err := splitPair(req.ID, "form template")
	if err != nil {
		return infer.ReadResponse[FormTemplateArgs, FormTemplateState]{}, err
	}
	base, err := formsBase(ctx)
	if err != nil {
		return infer.ReadResponse[FormTemplateArgs, FormTemplateState]{}, err
	}
	var out struct {
		Design  json.RawMessage `json:"design"`
		Publish json.RawMessage `json:"publish"`
	}
	err = client(ctx).Call(ctx, jira.Request{Base: base, Method: http.MethodGet, Path: "/project/" + url.PathEscape(project) + "/form/" + url.PathEscape(formID)}, &out)
	if err != nil {
		if isGone(err) {
			return infer.ReadResponse[FormTemplateArgs, FormTemplateState]{}, nil
		}
		return infer.ReadResponse[FormTemplateArgs, FormTemplateState]{}, err
	}
	args := req.State.FormTemplateArgs
	if args.Design == "" { // import: take the remote design
		args.Project = project
		args.Design = string(out.Design)
		if len(out.Publish) > 0 && string(out.Publish) != "null" {
			p := string(out.Publish)
			args.Publish = &p
		}
	}
	return infer.ReadResponse[FormTemplateArgs, FormTemplateState]{ID: req.ID, Inputs: args, State: FormTemplateState{FormTemplateArgs: args, FormID: formID}}, nil
}

// Diff replaces the template when it moves to another project, but not when the
// project reference changes form or follows a key rename.
func (*FormTemplate) Diff(ctx context.Context, req infer.DiffRequest[FormTemplateArgs, FormTemplateState]) (infer.DiffResponse, error) {
	diff := diffInputs(req.State.FormTemplateArgs, req.Inputs, diffSpec{replace: []string{"project"}})
	if err := projectDiff(ctx, diff, req.State.Project, req.Inputs.Project); err != nil {
		return infer.DiffResponse{}, err
	}
	return diffResponse(diff, false), nil
}

// Update replaces the template design. The id keeps the project reference it was
// created with, which Jira still resolves after a key rename.
func (*FormTemplate) Update(ctx context.Context, req infer.UpdateRequest[FormTemplateArgs, FormTemplateState]) (infer.UpdateResponse[FormTemplateState], error) {
	state := FormTemplateState{FormTemplateArgs: req.Inputs, FormID: req.State.FormID}
	if req.DryRun {
		return infer.UpdateResponse[FormTemplateState]{Output: state}, nil
	}
	body, err := req.Inputs.body()
	if err != nil {
		return infer.UpdateResponse[FormTemplateState]{}, err
	}
	project, formID, err := splitPair(req.ID, "form template")
	if err != nil {
		return infer.UpdateResponse[FormTemplateState]{}, err
	}
	base, err := formsBase(ctx)
	if err != nil {
		return infer.UpdateResponse[FormTemplateState]{}, err
	}
	err = client(ctx).Call(ctx, jira.Request{Base: base, Method: http.MethodPut, Path: "/project/" + url.PathEscape(project) + "/form/" + url.PathEscape(formID), Body: body}, nil)
	return infer.UpdateResponse[FormTemplateState]{Output: state}, err
}

// Delete removes the template.
func (*FormTemplate) Delete(ctx context.Context, req infer.DeleteRequest[FormTemplateState]) (infer.DeleteResponse, error) {
	project, formID, err := splitPair(req.ID, "form template")
	if err != nil {
		return infer.DeleteResponse{}, err
	}
	base, err := formsBase(ctx)
	if err != nil {
		return infer.DeleteResponse{}, err
	}
	err = client(ctx).Call(ctx, jira.Request{Base: base, Method: http.MethodDelete, Path: "/project/" + url.PathEscape(project) + "/form/" + url.PathEscape(formID)}, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

// ---------------------------------------------------------------------------
// AutomationRule

// AutomationRule manages a Jira Automation rule.
type AutomationRule struct{}

// AutomationRuleArgs are the inputs of an AutomationRule.
type AutomationRuleArgs struct {
	Rule    string `pulumi:"rule"`
	Enabled *bool  `pulumi:"enabled,optional"`
}

// AutomationRuleState is the state of an AutomationRule.
type AutomationRuleState struct {
	AutomationRuleArgs
}

// Annotate documents the resource.
func (r *AutomationRule) Annotate(a infer.Annotator) {
	a.SetToken("index", "AutomationRule")
	a.Describe(r, "A Jira Automation rule (Automation REST API v1, through the site gateway; API-token auth only). The id is the rule UUID. "+
		"Refresh detects deletion and the enabled state, not edits made in the rule builder. Delete disables the rule first, since Jira only deletes disabled rules. "+
		"The Automation API rejects scoped API tokens (including service account tokens), so use a classic API token; this resource is not yet verified against a real site.")
}

// Annotate documents the inputs.
func (a *AutomationRuleArgs) Annotate(an infer.Annotator) {
	an.Describe(&a.Rule, "The rule object as a JSON string, in the shape GET /rest/v1/rule/{uuid} returns under `rule` (trigger, components, ruleScope, …). Export an existing rule to start.")
	an.Describe(&a.Enabled, "Whether the rule runs. Defaults to true.")
}

func ruleState(enabled *bool) string {
	if enabled == nil || *enabled {
		return "ENABLED"
	}
	return "DISABLED"
}

func parseRule(rule string) (any, error) {
	var v any
	if err := json.Unmarshal([]byte(rule), &v); err != nil {
		return nil, fmt.Errorf("rule is not valid JSON: %w", err)
	}
	return v, nil
}

func setRuleState(ctx context.Context, base, uuid, state string) error {
	return client(ctx).Call(ctx, jira.Request{
		Base: base, Method: http.MethodPut, Path: "/rule/" + url.PathEscape(uuid) + "/state",
		Body: map[string]string{"value": state},
	}, nil)
}

// Create creates the rule and sets its state.
func (*AutomationRule) Create(ctx context.Context, req infer.CreateRequest[AutomationRuleArgs]) (infer.CreateResponse[AutomationRuleState], error) {
	state := AutomationRuleState{req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[AutomationRuleState]{Output: state}, nil
	}
	rule, err := parseRule(req.Inputs.Rule)
	if err != nil {
		return infer.CreateResponse[AutomationRuleState]{}, err
	}
	base, err := automationBase(ctx)
	if err != nil {
		return infer.CreateResponse[AutomationRuleState]{}, err
	}
	var out struct {
		RuleUUID string `json:"ruleUuid"`
	}
	if err := client(ctx).Call(ctx, jira.Request{Base: base, Method: http.MethodPost, Path: "/rule", Body: map[string]any{"rule": rule}}, &out); err != nil {
		return infer.CreateResponse[AutomationRuleState]{}, err
	}
	if err := setRuleState(ctx, base, out.RuleUUID, ruleState(req.Inputs.Enabled)); err != nil {
		// The rule exists: keep it in the state, so the next update finishes it instead
		// of creating a duplicate.
		return infer.CreateResponse[AutomationRuleState]{ID: out.RuleUUID, Output: state},
			infer.ResourceInitFailedError{Reasons: []string{"set the state of automation rule " + out.RuleUUID + ": " + err.Error()}}
	}
	return infer.CreateResponse[AutomationRuleState]{ID: out.RuleUUID, Output: state}, nil
}

// Read checks that the rule exists and refreshes its enabled state.
func (*AutomationRule) Read(ctx context.Context, req infer.ReadRequest[AutomationRuleArgs, AutomationRuleState]) (infer.ReadResponse[AutomationRuleArgs, AutomationRuleState], error) {
	base, err := automationBase(ctx)
	if err != nil {
		return infer.ReadResponse[AutomationRuleArgs, AutomationRuleState]{}, err
	}
	var out struct {
		Rule json.RawMessage `json:"rule"`
	}
	if err := client(ctx).Call(ctx, jira.Request{Base: base, Method: http.MethodGet, Path: "/rule/" + url.PathEscape(req.ID)}, &out); err != nil {
		if isGone(err) {
			return infer.ReadResponse[AutomationRuleArgs, AutomationRuleState]{}, nil
		}
		return infer.ReadResponse[AutomationRuleArgs, AutomationRuleState]{}, err
	}
	var meta struct {
		State string `json:"state"`
	}
	_ = json.Unmarshal(out.Rule, &meta)
	args := req.State.AutomationRuleArgs
	if args.Rule == "" { // import: take the remote rule
		args.Rule = string(out.Rule)
	}
	if meta.State != "" && (args.Enabled != nil || meta.State == "DISABLED") {
		enabled := meta.State == "ENABLED"
		args.Enabled = &enabled
	}
	return infer.ReadResponse[AutomationRuleArgs, AutomationRuleState]{ID: req.ID, Inputs: args, State: AutomationRuleState{args}}, nil
}

// Update replaces the rule when it changed and always sets its state.
func (*AutomationRule) Update(ctx context.Context, req infer.UpdateRequest[AutomationRuleArgs, AutomationRuleState]) (infer.UpdateResponse[AutomationRuleState], error) {
	state := AutomationRuleState{req.Inputs}
	if req.DryRun {
		return infer.UpdateResponse[AutomationRuleState]{Output: state}, nil
	}
	rule, err := parseRule(req.Inputs.Rule)
	if err != nil {
		return infer.UpdateResponse[AutomationRuleState]{}, err
	}
	base, err := automationBase(ctx)
	if err != nil {
		return infer.UpdateResponse[AutomationRuleState]{}, err
	}
	if req.Inputs.Rule != req.State.Rule {
		if err := client(ctx).Call(ctx, jira.Request{Base: base, Method: http.MethodPut, Path: "/rule/" + url.PathEscape(req.ID), Body: map[string]any{"rule": rule}}, nil); err != nil {
			return infer.UpdateResponse[AutomationRuleState]{}, err
		}
	}
	// Always set the state: after a create whose state call failed, the rule may not
	// be in the state its inputs ask for even when nothing else changed.
	if err := setRuleState(ctx, base, req.ID, ruleState(req.Inputs.Enabled)); err != nil {
		return infer.UpdateResponse[AutomationRuleState]{}, err
	}
	return infer.UpdateResponse[AutomationRuleState]{Output: state}, nil
}

// Delete disables, then deletes the rule.
func (*AutomationRule) Delete(ctx context.Context, req infer.DeleteRequest[AutomationRuleState]) (infer.DeleteResponse, error) {
	base, err := automationBase(ctx)
	if err != nil {
		return infer.DeleteResponse{}, err
	}
	if err := setRuleState(ctx, base, req.ID, "DISABLED"); err != nil {
		if isGone(err) {
			return infer.DeleteResponse{}, nil
		}
		return infer.DeleteResponse{}, err
	}
	err = client(ctx).Call(ctx, jira.Request{Base: base, Method: http.MethodDelete, Path: "/rule/" + url.PathEscape(req.ID)}, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}
