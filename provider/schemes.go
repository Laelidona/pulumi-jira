package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/pulumi/pulumi-go-provider/infer"

	"github.com/Laelidona/pulumi-jira/internal/jira"
)

// keepOrder returns prev when it holds the same elements as remote, so a refresh does
// not report a diff that is only Jira's ordering; otherwise remote, sorted.
func keepOrder[T comparable](prev, remote []T, less func(a, b T) int) []T {
	if sameElements(prev, remote) {
		return prev
	}
	out := slices.Clone(remote)
	slices.SortFunc(out, less)
	return out
}

func sameElements[T comparable](a, b []T) bool {
	if len(a) != len(b) {
		return false
	}
	count := map[T]int{}
	for _, x := range a {
		count[x]++
	}
	for _, x := range b {
		count[x]--
		if count[x] < 0 {
			return false
		}
	}
	return true
}

// difference returns the elements of a that are not in b.
func difference(a, b []string) []string {
	var out []string
	for _, x := range a {
		if !slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Priority

// Priority manages an issue priority.
type Priority struct{}

// PriorityArgs are the inputs of a Priority.
type PriorityArgs struct {
	Name        string  `pulumi:"name"`
	StatusColor string  `pulumi:"statusColor"`
	Description *string `pulumi:"description,optional"`
	AvatarID    *int    `pulumi:"avatarId,optional"`
}

// PriorityState is the state of a Priority.
type PriorityState struct {
	PriorityArgs
}

// Annotate documents the resource.
func (r *Priority) Annotate(a infer.Annotator) {
	a.SetToken("index", "Priority")
	a.Describe(r, "An issue priority (REST API v3 `/priority`). Delete runs as a Jira task, which the provider waits for.")
}

// Annotate documents the inputs.
func (a *PriorityArgs) Annotate(an infer.Annotator) {
	an.Describe(&a.StatusColor, "Hex colour, for example #FF5630.")
	an.Describe(&a.AvatarID, "Priority icon avatar id. When unset, Jira's built-in medium priority icon is used (Jira requires an icon), or the first system priority avatar if Jira no longer accepts icon URLs.")
}

// defaultPriorityIcon is Jira's built-in medium priority icon, sent when avatarId is unset.
// Atlassian announced the end of iconUrl; when Jira rejects it, the provider falls back
// to the first system priority avatar.
const defaultPriorityIcon = "/images/icons/priorities/medium.svg"

func priorityBody(a PriorityArgs, prev *PriorityArgs) map[string]any {
	b := map[string]any{"name": a.Name, "statusColor": a.StatusColor}
	if prev == nil {
		prev = &PriorityArgs{}
	}
	setOpt(b, "description", a.Description, prev.Description, "")
	if a.AvatarID != nil {
		b["avatarId"] = *a.AvatarID
	} else if prev.AvatarID != nil || prev.Name == "" {
		// Jira requires an icon at creation, and one in place of a removed avatar.
		b["iconUrl"] = defaultPriorityIcon
	}
	return b
}

// sendPriority sends a priority body. If Jira refuses the default iconUrl, it retries
// with the first system priority avatar.
func sendPriority(ctx context.Context, method, path string, body map[string]any, out any) error {
	c := client(ctx)
	err := c.Do(ctx, method, path, nil, body, out)
	var apiErr *jira.APIError
	if _, usesIcon := body["iconUrl"]; !usesIcon || !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest ||
		!strings.Contains(strings.ToLower(apiErr.Body), "iconurl") {
		return err
	}
	var avatars struct {
		System []struct {
			ID string `json:"id"`
		} `json:"system"`
	}
	if aErr := c.Do(ctx, http.MethodGet, "/avatar/priority/system", nil, nil, &avatars); aErr != nil || len(avatars.System) == 0 {
		return err
	}
	id, convErr := strconv.Atoi(avatars.System[0].ID)
	if convErr != nil {
		return err
	}
	delete(body, "iconUrl")
	body["avatarId"] = id
	return c.Do(ctx, method, path, nil, body, out)
}

// Create creates the priority.
func (*Priority) Create(ctx context.Context, req infer.CreateRequest[PriorityArgs]) (infer.CreateResponse[PriorityState], error) {
	state := PriorityState{req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[PriorityState]{Output: state}, nil
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := sendPriority(ctx, http.MethodPost, "/priority", priorityBody(req.Inputs, nil), &out); err != nil {
		return infer.CreateResponse[PriorityState]{}, err
	}
	return infer.CreateResponse[PriorityState]{ID: out.ID, Output: state}, nil
}

// Read refreshes the priority.
func (*Priority) Read(ctx context.Context, req infer.ReadRequest[PriorityArgs, PriorityState]) (infer.ReadResponse[PriorityArgs, PriorityState], error) {
	var out struct {
		Name        string `json:"name"`
		StatusColor string `json:"statusColor"`
		Description string `json:"description"`
		AvatarID    int    `json:"avatarId"`
	}
	if err := client(ctx).Do(ctx, http.MethodGet, "/priority/"+url.PathEscape(req.ID), nil, nil, &out); err != nil {
		if isGone(err) {
			return infer.ReadResponse[PriorityArgs, PriorityState]{}, nil
		}
		return infer.ReadResponse[PriorityArgs, PriorityState]{}, err
	}
	prev := req.State.PriorityArgs
	args := PriorityArgs{
		Name:        out.Name,
		StatusColor: out.StatusColor,
		Description: refreshed(prev.Description, out.Description),
		AvatarID:    prev.AvatarID,
	}
	if prev.AvatarID != nil {
		args.AvatarID = &out.AvatarID
	}
	return infer.ReadResponse[PriorityArgs, PriorityState]{ID: req.ID, Inputs: args, State: PriorityState{args}}, nil
}

// Update changes the priority.
func (*Priority) Update(ctx context.Context, req infer.UpdateRequest[PriorityArgs, PriorityState]) (infer.UpdateResponse[PriorityState], error) {
	state := PriorityState{req.Inputs}
	if req.DryRun {
		return infer.UpdateResponse[PriorityState]{Output: state}, nil
	}
	err := sendPriority(ctx, http.MethodPut, "/priority/"+url.PathEscape(req.ID), priorityBody(req.Inputs, &req.State.PriorityArgs), nil)
	return infer.UpdateResponse[PriorityState]{Output: state}, err
}

// Delete deletes the priority and waits for Jira's task.
func (*Priority) Delete(ctx context.Context, req infer.DeleteRequest[PriorityState]) (infer.DeleteResponse, error) {
	// Jira adds every new priority to the default priority scheme and refuses to
	// delete a priority that is still in a scheme (409 "Priority is still in use").
	if err := removeFromPrioritySchemes(ctx, req.ID); err != nil {
		return infer.DeleteResponse{}, err
	}
	err := client(ctx).DoTask(ctx, http.MethodDelete, "/priority/"+url.PathEscape(req.ID), nil, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

func removeFromPrioritySchemes(ctx context.Context, priorityID string) error {
	type scheme struct {
		ID                string `json:"id"`
		DefaultPriorityID string `json:"defaultPriorityId"`
		Priorities        struct {
			Values []struct {
				ID string `json:"id"`
			} `json:"values"`
		} `json:"priorities"`
	}
	c := client(ctx)
	schemes, err := jira.All[scheme](ctx, c, "/priorityscheme", url.Values{"expand": {"priorities"}})
	if err != nil {
		return fmt.Errorf("list priority schemes: %w", err)
	}
	for _, sc := range schemes {
		for _, p := range sc.Priorities.Values {
			if p.ID != priorityID {
				continue
			}
			if sc.DefaultPriorityID == priorityID {
				return fmt.Errorf("priority %s is the default of priority scheme %s: change the default first", priorityID, sc.ID)
			}
			// Jira asks where issues with the removed priority go: the scheme's default.
			body := map[string]any{
				"priorities": map[string]any{"remove": map[string]any{"ids": []int64{mustInt(priorityID)}}},
				"mappings":   map[string]any{"in": map[string]int64{priorityID: mustInt(sc.DefaultPriorityID)}},
			}
			if err := c.DoTask(ctx, http.MethodPut, "/priorityscheme/"+url.PathEscape(sc.ID), nil, body); err != nil {
				return fmt.Errorf("remove priority %s from priority scheme %s: %w", priorityID, sc.ID, err)
			}
		}
	}
	return nil
}

func mustInt(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

// ---------------------------------------------------------------------------
// ScreenScheme

// ScreenScheme maps issue operations to screens.
type ScreenScheme struct{}

// ScreenSchemeArgs are the inputs of a ScreenScheme.
type ScreenSchemeArgs struct {
	Name            string  `pulumi:"name"`
	Description     *string `pulumi:"description,optional"`
	DefaultScreenID string  `pulumi:"defaultScreenId"`
	ViewScreenID    *string `pulumi:"viewScreenId,optional"`
	EditScreenID    *string `pulumi:"editScreenId,optional"`
	CreateScreenID  *string `pulumi:"createScreenId,optional"`
}

// ScreenSchemeState is the state of a ScreenScheme.
type ScreenSchemeState struct {
	ScreenSchemeArgs
}

// Annotate documents the resource.
func (r *ScreenScheme) Annotate(a infer.Annotator) {
	a.SetToken("index", "ScreenScheme")
	a.Describe(r, "A screen scheme (REST API v3 `/screenscheme`): which Screen is shown for each issue operation.")
}

// Annotate documents the inputs.
func (a *ScreenSchemeArgs) Annotate(an infer.Annotator) {
	an.Describe(&a.DefaultScreenID, "Screen used for any operation without its own screen.")
}

// screens is the screens object of a create (prev nil, numbers) or an update (strings,
// with null for a mapping that was removed: Jira keeps a mapping the update leaves out).
func (a ScreenSchemeArgs) screens(prev *ScreenSchemeArgs) (map[string]any, error) {
	out := map[string]any{}
	if prev == nil {
		for key, v := range map[string]*string{"default": &a.DefaultScreenID, "view": a.ViewScreenID, "edit": a.EditScreenID, "create": a.CreateScreenID} {
			if v == nil {
				continue
			}
			n, err := strconv.ParseInt(*v, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("%s screen id %q is not numeric", key, *v)
			}
			out[key] = n
		}
		return out, nil
	}
	out["default"] = a.DefaultScreenID
	setOpt(out, "view", a.ViewScreenID, prev.ViewScreenID, nil)
	setOpt(out, "edit", a.EditScreenID, prev.EditScreenID, nil)
	setOpt(out, "create", a.CreateScreenID, prev.CreateScreenID, nil)
	return out, nil
}

// Create creates the screen scheme.
func (*ScreenScheme) Create(ctx context.Context, req infer.CreateRequest[ScreenSchemeArgs]) (infer.CreateResponse[ScreenSchemeState], error) {
	state := ScreenSchemeState{req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[ScreenSchemeState]{Output: state}, nil
	}
	screens, err := req.Inputs.screens(nil)
	if err != nil {
		return infer.CreateResponse[ScreenSchemeState]{}, err
	}
	body := map[string]any{"name": req.Inputs.Name, "screens": screens}
	if req.Inputs.Description != nil {
		body["description"] = *req.Inputs.Description
	}
	var out struct {
		ID int64 `json:"id"`
	}
	if err := client(ctx).Do(ctx, http.MethodPost, "/screenscheme", nil, body, &out); err != nil {
		return infer.CreateResponse[ScreenSchemeState]{}, err
	}
	return infer.CreateResponse[ScreenSchemeState]{ID: strconv.FormatInt(out.ID, 10), Output: state}, nil
}

// Read refreshes the screen scheme.
func (*ScreenScheme) Read(ctx context.Context, req infer.ReadRequest[ScreenSchemeArgs, ScreenSchemeState]) (infer.ReadResponse[ScreenSchemeArgs, ScreenSchemeState], error) {
	type scheme struct {
		ID          int64            `json:"id"`
		Name        string           `json:"name"`
		Description string           `json:"description"`
		Screens     map[string]int64 `json:"screens"`
	}
	values, err := jira.All[scheme](ctx, client(ctx), "/screenscheme", url.Values{"id": {req.ID}})
	if err != nil {
		if isGone(err) {
			return infer.ReadResponse[ScreenSchemeArgs, ScreenSchemeState]{}, nil
		}
		return infer.ReadResponse[ScreenSchemeArgs, ScreenSchemeState]{}, err
	}
	for _, s := range values {
		if strconv.FormatInt(s.ID, 10) != req.ID {
			continue
		}
		screen := func(key string) *string {
			if id, ok := s.Screens[key]; ok && id != 0 {
				v := strconv.FormatInt(id, 10)
				return &v
			}
			return nil
		}
		args := ScreenSchemeArgs{
			Name:           s.Name,
			Description:    refreshed(req.State.Description, s.Description),
			ViewScreenID:   screen("view"),
			EditScreenID:   screen("edit"),
			CreateScreenID: screen("create"),
		}
		if d := screen("default"); d != nil {
			args.DefaultScreenID = *d
		}
		return infer.ReadResponse[ScreenSchemeArgs, ScreenSchemeState]{ID: req.ID, Inputs: args, State: ScreenSchemeState{args}}, nil
	}
	return infer.ReadResponse[ScreenSchemeArgs, ScreenSchemeState]{}, nil
}

// Update changes the screen scheme.
func (*ScreenScheme) Update(ctx context.Context, req infer.UpdateRequest[ScreenSchemeArgs, ScreenSchemeState]) (infer.UpdateResponse[ScreenSchemeState], error) {
	state := ScreenSchemeState{req.Inputs}
	if req.DryRun {
		return infer.UpdateResponse[ScreenSchemeState]{Output: state}, nil
	}
	screens, err := req.Inputs.screens(&req.State.ScreenSchemeArgs)
	if err != nil {
		return infer.UpdateResponse[ScreenSchemeState]{}, err
	}
	body := map[string]any{"name": req.Inputs.Name, "screens": screens}
	setOpt(body, "description", req.Inputs.Description, req.State.Description, "")
	err = client(ctx).Do(ctx, http.MethodPut, "/screenscheme/"+url.PathEscape(req.ID), nil, body, nil)
	return infer.UpdateResponse[ScreenSchemeState]{Output: state}, err
}

// Delete removes the screen scheme.
func (*ScreenScheme) Delete(ctx context.Context, req infer.DeleteRequest[ScreenSchemeState]) (infer.DeleteResponse, error) {
	err := client(ctx).Do(ctx, http.MethodDelete, "/screenscheme/"+url.PathEscape(req.ID), nil, nil, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

// ---------------------------------------------------------------------------
// IssueTypeScheme

// IssueTypeScheme groups the issue types a project can use.
type IssueTypeScheme struct{}

// IssueTypeSchemeArgs are the inputs of an IssueTypeScheme.
type IssueTypeSchemeArgs struct {
	Name               string   `pulumi:"name"`
	Description        *string  `pulumi:"description,optional"`
	IssueTypeIDs       []string `pulumi:"issueTypeIds"`
	DefaultIssueTypeID *string  `pulumi:"defaultIssueTypeId,optional"`
}

// IssueTypeSchemeState is the state of an IssueTypeScheme.
type IssueTypeSchemeState struct {
	IssueTypeSchemeArgs
}

// Annotate documents the resource.
func (r *IssueTypeScheme) Annotate(a infer.Annotator) {
	a.SetToken("index", "IssueTypeScheme")
	a.Describe(r, "An issue type scheme (REST API v3 `/issuetypescheme`). Membership changes add and remove issue types; the display order is not managed.")
}

// Annotate documents the inputs.
func (a *IssueTypeSchemeArgs) Annotate(an infer.Annotator) {
	an.Describe(&a.DefaultIssueTypeID, "Must be one of issueTypeIds.")
}

func issueTypeSchemeDetails(a IssueTypeSchemeArgs, prev *IssueTypeSchemeArgs) map[string]any {
	b := map[string]any{"name": a.Name}
	if prev == nil {
		prev = &IssueTypeSchemeArgs{}
	}
	setOpt(b, "description", a.Description, prev.Description, "")
	setOpt(b, "defaultIssueTypeId", a.DefaultIssueTypeID, prev.DefaultIssueTypeID, nil)
	return b
}

// Diff compares issue types as a set: the display order is not managed.
func (*IssueTypeScheme) Diff(_ context.Context, req infer.DiffRequest[IssueTypeSchemeArgs, IssueTypeSchemeState]) (infer.DiffResponse, error) {
	return diffResponse(diffInputs(req.State.IssueTypeSchemeArgs, req.Inputs, diffSpec{sets: []string{"issueTypeIds"}}), false), nil
}

// Create creates the scheme.
func (*IssueTypeScheme) Create(ctx context.Context, req infer.CreateRequest[IssueTypeSchemeArgs]) (infer.CreateResponse[IssueTypeSchemeState], error) {
	state := IssueTypeSchemeState{req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[IssueTypeSchemeState]{Output: state}, nil
	}
	body := issueTypeSchemeDetails(req.Inputs, nil)
	body["issueTypeIds"] = req.Inputs.IssueTypeIDs
	var out struct {
		ID string `json:"issueTypeSchemeId"`
	}
	if err := client(ctx).Do(ctx, http.MethodPost, "/issuetypescheme", nil, body, &out); err != nil {
		return infer.CreateResponse[IssueTypeSchemeState]{}, err
	}
	return infer.CreateResponse[IssueTypeSchemeState]{ID: out.ID, Output: state}, nil
}

// Read refreshes the scheme and its issue types.
func (*IssueTypeScheme) Read(ctx context.Context, req infer.ReadRequest[IssueTypeSchemeArgs, IssueTypeSchemeState]) (infer.ReadResponse[IssueTypeSchemeArgs, IssueTypeSchemeState], error) {
	type scheme struct {
		ID                 string `json:"id"`
		Name               string `json:"name"`
		Description        string `json:"description"`
		DefaultIssueTypeID string `json:"defaultIssueTypeId"`
	}
	c := client(ctx)
	schemes, err := jira.All[scheme](ctx, c, "/issuetypescheme", url.Values{"id": {req.ID}})
	if err != nil {
		if isGone(err) {
			return infer.ReadResponse[IssueTypeSchemeArgs, IssueTypeSchemeState]{}, nil
		}
		return infer.ReadResponse[IssueTypeSchemeArgs, IssueTypeSchemeState]{}, err
	}
	idx := slices.IndexFunc(schemes, func(s scheme) bool { return s.ID == req.ID })
	if idx < 0 {
		return infer.ReadResponse[IssueTypeSchemeArgs, IssueTypeSchemeState]{}, nil
	}
	s := schemes[idx]
	mappings, err := jira.All[struct {
		IssueTypeID string `json:"issueTypeId"`
	}](ctx, c, "/issuetypescheme/mapping", url.Values{"issueTypeSchemeId": {req.ID}})
	if err != nil {
		return infer.ReadResponse[IssueTypeSchemeArgs, IssueTypeSchemeState]{}, err
	}
	remote := make([]string, 0, len(mappings))
	for _, m := range mappings {
		remote = append(remote, m.IssueTypeID)
	}
	prev := req.State.IssueTypeSchemeArgs
	args := IssueTypeSchemeArgs{
		Name:               s.Name,
		Description:        refreshed(prev.Description, s.Description),
		IssueTypeIDs:       keepOrder(prev.IssueTypeIDs, remote, strings.Compare),
		DefaultIssueTypeID: refreshed(prev.DefaultIssueTypeID, s.DefaultIssueTypeID),
	}
	return infer.ReadResponse[IssueTypeSchemeArgs, IssueTypeSchemeState]{ID: req.ID, Inputs: args, State: IssueTypeSchemeState{args}}, nil
}

// Update adds new issue types, updates the details (so a new default exists first), then
// removes issue types that left the list.
func (*IssueTypeScheme) Update(ctx context.Context, req infer.UpdateRequest[IssueTypeSchemeArgs, IssueTypeSchemeState]) (infer.UpdateResponse[IssueTypeSchemeState], error) {
	state := IssueTypeSchemeState{req.Inputs}
	if req.DryRun {
		return infer.UpdateResponse[IssueTypeSchemeState]{Output: state}, nil
	}
	c := client(ctx)
	base := "/issuetypescheme/" + url.PathEscape(req.ID)
	if added := difference(req.Inputs.IssueTypeIDs, req.State.IssueTypeIDs); len(added) > 0 {
		if err := c.Do(ctx, http.MethodPut, base+"/issuetype", nil, map[string]any{"issueTypeIds": added}, nil); err != nil {
			return infer.UpdateResponse[IssueTypeSchemeState]{}, err
		}
	}
	if err := c.Do(ctx, http.MethodPut, base, nil, issueTypeSchemeDetails(req.Inputs, &req.State.IssueTypeSchemeArgs), nil); err != nil {
		return infer.UpdateResponse[IssueTypeSchemeState]{}, err
	}
	for _, id := range difference(req.State.IssueTypeIDs, req.Inputs.IssueTypeIDs) {
		if err := c.Do(ctx, http.MethodDelete, base+"/issuetype/"+url.PathEscape(id), nil, nil, nil); err != nil && !isGone(err) {
			return infer.UpdateResponse[IssueTypeSchemeState]{}, err
		}
	}
	return infer.UpdateResponse[IssueTypeSchemeState]{Output: state}, nil
}

// Delete removes the scheme. Jira refuses while projects use it.
func (*IssueTypeScheme) Delete(ctx context.Context, req infer.DeleteRequest[IssueTypeSchemeState]) (infer.DeleteResponse, error) {
	err := client(ctx).Do(ctx, http.MethodDelete, "/issuetypescheme/"+url.PathEscape(req.ID), nil, nil, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

// ---------------------------------------------------------------------------
// PermissionScheme

// PermissionScheme manages a permission scheme and its complete list of grants.
type PermissionScheme struct{}

// PermissionGrant is one grant of a permission to a holder.
type PermissionGrant struct {
	Permission      string  `pulumi:"permission"`
	HolderType      string  `pulumi:"holderType"`
	HolderParameter *string `pulumi:"holderParameter,optional"`
}

// Annotate documents the grant.
func (g *PermissionGrant) Annotate(a infer.Annotator) {
	a.SetToken("index", "PermissionGrant")
	a.Describe(&g.Permission, "Permission key, for example BROWSE_PROJECTS or ADMINISTER_PROJECTS.")
	a.Describe(&g.HolderType, "Holder type, for example group, projectRole, user, applicationRole, projectLead, reporter, assignee or anyone.")
	a.Describe(&g.HolderParameter, "Holder value: group id for group, role id for projectRole, account id for user; omit for holder types without one.")
}

// PermissionSchemeArgs are the inputs of a PermissionScheme.
type PermissionSchemeArgs struct {
	Name        string            `pulumi:"name"`
	Description *string           `pulumi:"description,optional"`
	Permissions []PermissionGrant `pulumi:"permissions"`
}

// PermissionSchemeState is the state of a PermissionScheme.
type PermissionSchemeState struct {
	PermissionSchemeArgs
}

// Annotate documents the resource.
func (r *PermissionScheme) Annotate(a infer.Annotator) {
	a.SetToken("index", "PermissionScheme")
	a.Describe(r, "A permission scheme (REST API v3 `/permissionscheme`). `permissions` is authoritative: every update replaces all grants.")
}

type grantKey struct{ permission, holderType, parameter string }

func (g PermissionGrant) key() grantKey {
	p := ""
	if g.HolderParameter != nil {
		p = *g.HolderParameter
	}
	return grantKey{g.Permission, g.HolderType, p}
}

// Diff compares grants as a set, so reordering them changes nothing.
func (*PermissionScheme) Diff(_ context.Context, req infer.DiffRequest[PermissionSchemeArgs, PermissionSchemeState]) (infer.DiffResponse, error) {
	same := func(a, b any) bool { return sameGrants(a.([]PermissionGrant), b.([]PermissionGrant)) }
	diff := diffInputs(req.State.PermissionSchemeArgs, req.Inputs, diffSpec{same: map[string]func(a, b any) bool{"permissions": same}})
	return diffResponse(diff, false), nil
}

func permissionSchemeBody(a PermissionSchemeArgs, prev *string) map[string]any {
	grants := make([]map[string]any, 0, len(a.Permissions))
	for _, g := range a.Permissions {
		holder := map[string]any{"type": g.HolderType}
		if g.HolderParameter != nil {
			// Jira recommends value over parameter (group names can change).
			holder["value"] = *g.HolderParameter
		}
		grants = append(grants, map[string]any{"permission": g.Permission, "holder": holder})
	}
	b := map[string]any{"name": a.Name, "permissions": grants}
	setOpt(b, "description", a.Description, prev, "")
	return b
}

// Create creates the scheme with its grants.
func (*PermissionScheme) Create(ctx context.Context, req infer.CreateRequest[PermissionSchemeArgs]) (infer.CreateResponse[PermissionSchemeState], error) {
	state := PermissionSchemeState{req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[PermissionSchemeState]{Output: state}, nil
	}
	var out struct {
		ID int64 `json:"id"`
	}
	if err := client(ctx).Do(ctx, http.MethodPost, "/permissionscheme", nil, permissionSchemeBody(req.Inputs, nil), &out); err != nil {
		return infer.CreateResponse[PermissionSchemeState]{}, err
	}
	return infer.CreateResponse[PermissionSchemeState]{ID: strconv.FormatInt(out.ID, 10), Output: state}, nil
}

// Read refreshes the scheme and its grants.
func (*PermissionScheme) Read(ctx context.Context, req infer.ReadRequest[PermissionSchemeArgs, PermissionSchemeState]) (infer.ReadResponse[PermissionSchemeArgs, PermissionSchemeState], error) {
	var out struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Permissions []struct {
			Permission string `json:"permission"`
			Holder     struct {
				Type      string `json:"type"`
				Parameter string `json:"parameter"`
				Value     string `json:"value"`
			} `json:"holder"`
		} `json:"permissions"`
	}
	q := url.Values{"expand": {"permissions"}}
	if err := client(ctx).Do(ctx, http.MethodGet, "/permissionscheme/"+url.PathEscape(req.ID), q, nil, &out); err != nil {
		if isGone(err) {
			return infer.ReadResponse[PermissionSchemeArgs, PermissionSchemeState]{}, nil
		}
		return infer.ReadResponse[PermissionSchemeArgs, PermissionSchemeState]{}, err
	}
	prev := req.State.PermissionSchemeArgs
	remote := make([]PermissionGrant, 0, len(out.Permissions))
	for _, g := range out.Permissions {
		grant := PermissionGrant{Permission: g.Permission, HolderType: g.Holder.Type}
		param := g.Holder.Value
		if param == "" {
			param = g.Holder.Parameter
		}
		if param != "" {
			grant.HolderParameter = &param
		}
		remote = append(remote, grant)
	}
	args := PermissionSchemeArgs{
		Name:        out.Name,
		Description: refreshed(prev.Description, out.Description),
		Permissions: remote,
	}
	if sameGrants(prev.Permissions, remote) {
		args.Permissions = prev.Permissions
	} else {
		sort.Slice(args.Permissions, func(i, j int) bool {
			a, b := args.Permissions[i].key(), args.Permissions[j].key()
			return a.permission+"\x00"+a.holderType+"\x00"+a.parameter < b.permission+"\x00"+b.holderType+"\x00"+b.parameter
		})
	}
	return infer.ReadResponse[PermissionSchemeArgs, PermissionSchemeState]{ID: req.ID, Inputs: args, State: PermissionSchemeState{args}}, nil
}

func sameGrants(a, b []PermissionGrant) bool {
	ka := make([]grantKey, 0, len(a))
	for _, g := range a {
		ka = append(ka, g.key())
	}
	kb := make([]grantKey, 0, len(b))
	for _, g := range b {
		kb = append(kb, g.key())
	}
	return sameElements(ka, kb)
}

// Update replaces name, description and all grants.
func (*PermissionScheme) Update(ctx context.Context, req infer.UpdateRequest[PermissionSchemeArgs, PermissionSchemeState]) (infer.UpdateResponse[PermissionSchemeState], error) {
	state := PermissionSchemeState{req.Inputs}
	if req.DryRun {
		return infer.UpdateResponse[PermissionSchemeState]{Output: state}, nil
	}
	err := client(ctx).Do(ctx, http.MethodPut, "/permissionscheme/"+url.PathEscape(req.ID), nil, permissionSchemeBody(req.Inputs, req.State.Description), nil)
	return infer.UpdateResponse[PermissionSchemeState]{Output: state}, err
}

// Delete removes the scheme.
func (*PermissionScheme) Delete(ctx context.Context, req infer.DeleteRequest[PermissionSchemeState]) (infer.DeleteResponse, error) {
	err := client(ctx).Do(ctx, http.MethodDelete, "/permissionscheme/"+url.PathEscape(req.ID), nil, nil, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}

// ---------------------------------------------------------------------------
// CustomFieldContext

// CustomFieldContext manages a context of a custom field. Its id is "<fieldId>/<contextId>".
type CustomFieldContext struct{}

// CustomFieldContextArgs are the inputs of a CustomFieldContext.
type CustomFieldContextArgs struct {
	FieldID      string   `pulumi:"fieldId" provider:"replaceOnChanges"`
	Name         string   `pulumi:"name"`
	Description  *string  `pulumi:"description,optional"`
	ProjectIDs   []string `pulumi:"projectIds,optional" provider:"replaceOnChanges"`
	IssueTypeIDs []string `pulumi:"issueTypeIds,optional"`
}

// CustomFieldContextState is the state of a CustomFieldContext.
type CustomFieldContextState struct {
	CustomFieldContextArgs
	ContextID string `pulumi:"contextId"`
}

// Annotate documents the resource.
func (r *CustomFieldContext) Annotate(a infer.Annotator) {
	a.SetToken("index", "CustomFieldContext")
	a.Describe(r, "A custom field context (REST API v3 `/field/{fieldId}/context`). Import with id `<fieldId>/<contextId>`.")
}

// Annotate documents the inputs.
func (a *CustomFieldContextArgs) Annotate(an infer.Annotator) {
	an.Describe(&a.FieldID, "Custom field id, for example customfield_10050.")
	an.Describe(&a.ProjectIDs, "Projects the context applies to; empty means global. Changing it replaces the context (and drops its options and default value), because Jira no longer lets a global context gain projects.")
	an.Describe(&a.IssueTypeIDs, "Issue types the context applies to; empty means all issue types. Updated in place.")
}

func splitContextID(id string) (string, string, error) {
	field, ctxID, ok := strings.Cut(id, "/")
	if !ok || field == "" || ctxID == "" {
		return "", "", fmt.Errorf("custom field context id %q must be <fieldId>/<contextId>", id)
	}
	return field, ctxID, nil
}

// Create creates the context.
func (*CustomFieldContext) Create(ctx context.Context, req infer.CreateRequest[CustomFieldContextArgs]) (infer.CreateResponse[CustomFieldContextState], error) {
	state := CustomFieldContextState{CustomFieldContextArgs: req.Inputs}
	if req.DryRun {
		return infer.CreateResponse[CustomFieldContextState]{Output: state}, nil
	}
	body := map[string]any{"name": req.Inputs.Name, "projectIds": nonNil(req.Inputs.ProjectIDs), "issueTypeIds": nonNil(req.Inputs.IssueTypeIDs)}
	if req.Inputs.Description != nil {
		body["description"] = *req.Inputs.Description
	}
	var out struct {
		ID string `json:"id"`
	}
	path := "/field/" + url.PathEscape(req.Inputs.FieldID) + "/context"
	if err := client(ctx).Do(ctx, http.MethodPost, path, nil, body, &out); err != nil {
		return infer.CreateResponse[CustomFieldContextState]{}, err
	}
	state.ContextID = out.ID
	return infer.CreateResponse[CustomFieldContextState]{ID: req.Inputs.FieldID + "/" + out.ID, Output: state}, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// Read refreshes the context, its projects and its issue types.
func (*CustomFieldContext) Read(ctx context.Context, req infer.ReadRequest[CustomFieldContextArgs, CustomFieldContextState]) (infer.ReadResponse[CustomFieldContextArgs, CustomFieldContextState], error) {
	fieldID, ctxID, err := splitContextID(req.ID)
	if err != nil {
		return infer.ReadResponse[CustomFieldContextArgs, CustomFieldContextState]{}, err
	}
	c := client(ctx)
	base := "/field/" + url.PathEscape(fieldID) + "/context"
	q := url.Values{"contextId": {ctxID}}
	contexts, err := jira.All[struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
	}](ctx, c, base, q)
	if err != nil {
		if isGone(err) {
			return infer.ReadResponse[CustomFieldContextArgs, CustomFieldContextState]{}, nil
		}
		return infer.ReadResponse[CustomFieldContextArgs, CustomFieldContextState]{}, err
	}
	idx := slices.IndexFunc(contexts, func(x struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
	}) bool {
		return x.ID == ctxID
	})
	if idx < 0 {
		return infer.ReadResponse[CustomFieldContextArgs, CustomFieldContextState]{}, nil
	}
	projects, err := jira.All[struct {
		ContextID string `json:"contextId"`
		ProjectID string `json:"projectId"`
	}](ctx, c, base+"/projectmapping", q)
	if err != nil {
		return infer.ReadResponse[CustomFieldContextArgs, CustomFieldContextState]{}, err
	}
	issueTypes, err := jira.All[struct {
		ContextID   string `json:"contextId"`
		IssueTypeID string `json:"issueTypeId"`
	}](ctx, c, base+"/issuetypemapping", q)
	if err != nil {
		return infer.ReadResponse[CustomFieldContextArgs, CustomFieldContextState]{}, err
	}
	var projectIDs, issueTypeIDs []string
	for _, p := range projects {
		if p.ContextID == ctxID && p.ProjectID != "" {
			projectIDs = append(projectIDs, p.ProjectID)
		}
	}
	for _, it := range issueTypes {
		if it.ContextID == ctxID && it.IssueTypeID != "" {
			issueTypeIDs = append(issueTypeIDs, it.IssueTypeID)
		}
	}
	prev := req.State.CustomFieldContextArgs
	args := CustomFieldContextArgs{
		FieldID:      fieldID,
		Name:         contexts[idx].Name,
		Description:  refreshed(prev.Description, contexts[idx].Description),
		ProjectIDs:   keepOrder(prev.ProjectIDs, projectIDs, strings.Compare),
		IssueTypeIDs: keepOrder(prev.IssueTypeIDs, issueTypeIDs, strings.Compare),
	}
	return infer.ReadResponse[CustomFieldContextArgs, CustomFieldContextState]{
		ID: req.ID, Inputs: args, State: CustomFieldContextState{CustomFieldContextArgs: args, ContextID: ctxID},
	}, nil
}

// Diff compares lists as sets and replaces the context when its projects change. The
// replacement deletes first: Jira rejects a second context on the same projects.
func (*CustomFieldContext) Diff(_ context.Context, req infer.DiffRequest[CustomFieldContextArgs, CustomFieldContextState]) (infer.DiffResponse, error) {
	diff := diffInputs(req.State.CustomFieldContextArgs, req.Inputs, diffSpec{
		replace: []string{"fieldId", "projectIds"},
		sets:    []string{"projectIds", "issueTypeIds"},
	})
	return diffResponse(diff, true), nil
}

// Update changes name and description and adds or removes issue types.
func (*CustomFieldContext) Update(ctx context.Context, req infer.UpdateRequest[CustomFieldContextArgs, CustomFieldContextState]) (infer.UpdateResponse[CustomFieldContextState], error) {
	state := CustomFieldContextState{CustomFieldContextArgs: req.Inputs, ContextID: req.State.ContextID}
	if req.DryRun {
		return infer.UpdateResponse[CustomFieldContextState]{Output: state}, nil
	}
	fieldID, ctxID, err := splitContextID(req.ID)
	if err != nil {
		return infer.UpdateResponse[CustomFieldContextState]{}, err
	}
	c := client(ctx)
	base := "/field/" + url.PathEscape(fieldID) + "/context/" + url.PathEscape(ctxID)
	details := map[string]any{"name": req.Inputs.Name}
	setOpt(details, "description", req.Inputs.Description, req.State.Description, "")
	if err := c.Do(ctx, http.MethodPut, base, nil, details, nil); err != nil {
		return infer.UpdateResponse[CustomFieldContextState]{}, err
	}
	if added := difference(req.Inputs.IssueTypeIDs, req.State.IssueTypeIDs); len(added) > 0 {
		if err := c.Do(ctx, http.MethodPut, base+"/issuetype", nil, map[string]any{"issueTypeIds": added}, nil); err != nil {
			return infer.UpdateResponse[CustomFieldContextState]{}, err
		}
	}
	if removed := difference(req.State.IssueTypeIDs, req.Inputs.IssueTypeIDs); len(removed) > 0 {
		if err := c.Do(ctx, http.MethodPost, base+"/issuetype/remove", nil, map[string]any{"issueTypeIds": removed}, nil); err != nil {
			return infer.UpdateResponse[CustomFieldContextState]{}, err
		}
	}
	return infer.UpdateResponse[CustomFieldContextState]{Output: state}, nil
}

// Delete removes the context.
func (*CustomFieldContext) Delete(ctx context.Context, req infer.DeleteRequest[CustomFieldContextState]) (infer.DeleteResponse, error) {
	fieldID, ctxID, err := splitContextID(req.ID)
	if err != nil {
		return infer.DeleteResponse{}, err
	}
	err = client(ctx).Do(ctx, http.MethodDelete, "/field/"+url.PathEscape(fieldID)+"/context/"+url.PathEscape(ctxID), nil, nil, nil)
	if isGone(err) {
		err = nil
	}
	return infer.DeleteResponse{}, err
}
