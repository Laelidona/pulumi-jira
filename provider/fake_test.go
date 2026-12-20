package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeJira is an in-memory stand-in for the Jira REST API v3 endpoints the provider uses.
// It mirrors the documented request and response shapes, not Jira's business rules.
type fakeJira struct {
	mu     sync.Mutex
	nextID int
	// objects[collection][id] holds the last body written for that object.
	objects map[string]map[string]map[string]any
	// tabs[screenID][tabID] holds tab names.
	tabs     map[string]map[string]string
	requests []string
	// schemeTypes[issueTypeSchemeID] lists its issue type ids; contexts keyed "<field>/<ctx>".
	schemeTypes map[string][]string
	contexts    map[string]map[string]any
	// taskPolls counts GET /task calls; async deletes finish on the second poll.
	taskPolls map[string]int
	// JSM, Forms and Automation state.
	orgs         map[string]string
	deskOrgs     map[string][]string
	requestTypes map[string]map[string]any
	forms        map[string]map[string]any
	rules        map[string]map[string]any
	experimental []string
	tenantCalls  int
	gatewayCalls int
	unschemed    map[string]bool
	// pendingUnscheme holds priority removals that apply when their task completes.
	pendingUnscheme map[string][]string
	// projectAliases maps a previous project key to the project id, like Jira after a rename.
	projectAliases map[string]string
	// Failure switches.
	cloudID         string
	rejectIconURL   bool
	dropProjectPost bool
	failRuleState   bool
	boardFilters    map[string]bool
	taskNeverEnds   bool
}

// numeric collections answer ids as JSON numbers, like Jira does.
var numericIDs = map[string]bool{"project": true, "role": true, "screens": true, "screenscheme": true, "permissionscheme": true}

func newFakeJira(t *testing.T) (*fakeJira, string) {
	t.Helper()
	f := &fakeJira{nextID: 10000, objects: map[string]map[string]map[string]any{}, tabs: map[string]map[string]string{},
		schemeTypes: map[string][]string{}, contexts: map[string]map[string]any{}, taskPolls: map[string]int{},
		orgs: map[string]string{}, deskOrgs: map[string][]string{}, requestTypes: map[string]map[string]any{},
		forms: map[string]map[string]any{}, rules: map[string]map[string]any{}, unschemed: map[string]bool{},
		pendingUnscheme: map[string][]string{}, projectAliases: map[string]string{}, cloudID: "cloud-1", boardFilters: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv.URL
}

func (f *fakeJira) get(collection, id string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.objects[collection][id]
}

func (f *fakeJira) count(collection string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.objects[collection])
}

func (f *fakeJira) newID() string {
	f.nextID++
	return strconv.Itoa(f.nextID)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func idValue(collection, id string) any {
	if numericIDs[collection] {
		n, _ := strconv.Atoi(id)
		return n
	}
	return id
}

// view turns a stored body into what Jira's GET returns.
func view(collection, id string, body map[string]any) map[string]any {
	out := map[string]any{"id": idValue(collection, id)}
	for k, v := range body {
		out[k] = v
	}
	switch collection {
	case "project", "component":
		if lead, ok := body["leadAccountId"]; ok {
			out["lead"] = map[string]any{"accountId": lead}
			delete(out, "leadAccountId")
		}
		if cat, ok := body["categoryId"]; ok {
			out["projectCategory"] = map[string]any{"id": strconv.Itoa(int(cat.(float64)))}
			delete(out, "categoryId")
		}
	case "field":
		out["schema"] = map[string]any{"custom": body["type"]}
		delete(out, "type")
	case "group":
		out["groupId"] = id
	}
	return out
}

func (f *fakeJira) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)

	if u, p, ok := r.BasicAuth(); !ok || u != "bot@example.com" || p != "token" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"errorMessages": []string{"auth"}})
		return
	}
	if r.Header.Get("X-ExperimentalApi") == "opt-in" {
		f.experimental = append(f.experimental, r.Method+" "+r.URL.Path)
	}
	if rest, ok := strings.CutPrefix(r.URL.Path, "/ex/jira/cloud-1"); ok {
		f.gatewayCalls++
		r.URL.Path = rest
	}
	switch {
	case r.URL.Path == "/_edge/tenant_info":
		f.tenantCalls++
		writeJSON(w, http.StatusOK, map[string]any{"cloudId": f.cloudID})
		return
	case strings.HasPrefix(r.URL.Path, "/rest/servicedeskapi/"):
		f.serveJSM(w, r, strings.Split(strings.TrimPrefix(r.URL.Path, "/rest/servicedeskapi/"), "/"))
		return
	case strings.HasPrefix(r.URL.Path, "/jira/forms/cloud/cloud-1/"):
		f.serveForms(w, r, strings.Split(strings.TrimPrefix(r.URL.Path, "/jira/forms/cloud/cloud-1/"), "/"))
		return
	case strings.HasPrefix(r.URL.Path, "/automation/public/jira/cloud-1/rest/v1/"):
		f.serveAutomation(w, r, strings.Split(strings.TrimPrefix(r.URL.Path, "/automation/public/jira/cloud-1/rest/v1/"), "/"))
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/rest/api/3/")
	parts := strings.Split(path, "/")
	var body map[string]any
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if body == nil {
		body = map[string]any{}
	}
	coll := parts[0]
	store := f.objects[coll]
	if store == nil {
		store = map[string]map[string]any{}
		f.objects[coll] = store
	}
	notFound := func() { writeJSON(w, http.StatusNotFound, map[string]any{"errorMessages": []string{"not found"}}) }

	switch {
	// --- groups
	case coll == "group" && len(parts) == 1 && r.Method == http.MethodPost:
		id := "g-" + f.newID()
		store[id] = body
		writeJSON(w, http.StatusCreated, view(coll, id, body))
	case coll == "group" && len(parts) == 2 && parts[1] == "bulk":
		id := r.URL.Query().Get("groupId")
		values := []any{}
		if b, ok := store[id]; ok {
			values = append(values, view(coll, id, b))
		}
		writeJSON(w, http.StatusOK, map[string]any{"values": values})
	case coll == "group" && len(parts) == 1 && r.Method == http.MethodDelete:
		id := r.URL.Query().Get("groupId")
		if _, ok := store[id]; !ok {
			notFound()
			return
		}
		delete(store, id)
		w.WriteHeader(http.StatusOK)

	// --- screens and tabs
	case coll == "screens" && len(parts) == 1 && r.Method == http.MethodGet:
		id := r.URL.Query().Get("id")
		values := []any{}
		if b, ok := store[id]; ok {
			values = append(values, view(coll, id, b))
		}
		writeJSON(w, http.StatusOK, map[string]any{"values": values})
	case coll == "screens" && len(parts) >= 3 && parts[2] == "tabs":
		f.serveTabs(w, r, parts, body, store)

	// --- custom fields
	case coll == "field" && len(parts) == 2 && parts[1] == "search":
		id := r.URL.Query().Get("id")
		values := []any{}
		if b, ok := store[id]; ok {
			values = append(values, view(coll, id, b))
		}
		writeJSON(w, http.StatusOK, map[string]any{"values": values})
	case coll == "field" && len(parts) == 3 && parts[2] == "trash":
		if _, ok := store[parts[1]]; !ok {
			notFound()
			return
		}
		delete(store, parts[1])
		w.WriteHeader(http.StatusOK)
	case coll == "field" && len(parts) == 1 && r.Method == http.MethodPost:
		id := "customfield_" + f.newID()
		store[id] = body
		writeJSON(w, http.StatusCreated, view(coll, id, body))

	// --- async tasks
	case coll == "task" && len(parts) == 2:
		f.taskPolls[parts[1]]++
		status := "RUNNING"
		if f.taskPolls[parts[1]] >= 2 && !f.taskNeverEnds {
			status = "COMPLETE"
			for _, id := range f.pendingUnscheme[parts[1]] {
				f.unschemed[id] = true
			}
			delete(f.pendingUnscheme, parts[1])
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": parts[1], "status": status})
	// --- priority schemes: like Jira, every priority sits in the default scheme until removed.
	case coll == "priorityscheme" && len(parts) == 1 && r.Method == http.MethodGet:
		prios := []any{}
		for id := range f.objects["priority"] {
			if !f.unschemed[id] {
				prios = append(prios, map[string]any{"id": id})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"isLast": true, "values": []any{
			map[string]any{"id": "10124", "isDefault": true, "defaultPriorityId": "3", "priorities": map[string]any{"values": prios, "isLast": true}},
		}})
	case coll == "priorityscheme" && len(parts) == 2 && r.Method == http.MethodPut:
		if _, ok := body["mappings"].(map[string]any)["in"]; !ok {
			writeJSON(w, http.StatusBadRequest, map[string]any{"errors": map[string]any{"mappings": "in mappings required"}})
			return
		}
		// Like Jira: 202 with a nested task; the removal only applies once it completes.
		remove, _ := body["priorities"].(map[string]any)["remove"].(map[string]any)
		task := f.newID()
		for _, id := range remove["ids"].([]any) {
			f.pendingUnscheme[task] = append(f.pendingUnscheme[task], strconv.Itoa(int(id.(float64))))
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"priorityScheme": map[string]any{"id": parts[1]},
			"task": map[string]any{"id": task, "self": "https://x/rest/api/3/task/" + task, "status": "ENQUEUED"}})
	case coll == "priority" && len(parts) == 2 && r.Method == http.MethodDelete:
		if _, ok := store[parts[1]]; !ok {
			notFound()
			return
		}
		if !f.unschemed[parts[1]] {
			writeJSON(w, http.StatusConflict, map[string]any{"errorMessages": []string{"Priority is still in use."}})
			return
		}
		delete(store, parts[1])
		task := f.newID()
		w.Header().Set("Location", "/rest/api/3/task/"+task)
		writeJSON(w, http.StatusSeeOther, map[string]any{"id": task, "status": "ENQUEUED"})

	// --- priorities need an icon; iconUrl can be switched off like Atlassian announced
	case coll == "priority" && len(parts) == 1 && r.Method == http.MethodPost:
		_, icon := body["iconUrl"]
		_, avatar := body["avatarId"]
		if icon && f.rejectIconURL {
			writeJSON(w, http.StatusBadRequest, map[string]any{"errors": map[string]any{"iconUrl": "The iconUrl is no longer supported."}})
			return
		}
		if !icon && !avatar {
			writeJSON(w, http.StatusBadRequest, map[string]any{"errors": map[string]any{"iconUrl and avatarId": "The avatarId and iconUrl are both not provided."}})
			return
		}
		id := f.newID()
		store[id] = body
		writeJSON(w, http.StatusCreated, map[string]any{"id": id})
	case coll == "avatar" && len(parts) == 3 && parts[1] == "priority" && parts[2] == "system":
		writeJSON(w, http.StatusOK, map[string]any{"system": []any{map[string]any{"id": "10551"}, map[string]any{"id": "10552"}}})

	// --- filters: like Jira, a missing filter answers 404 on read but 400 on delete,
	// and so does a filter a board uses; the update call ignores favourite.
	case coll == "filter" && len(parts) == 2 && r.Method == http.MethodDelete:
		if _, ok := store[parts[1]]; !ok {
			writeJSON(w, http.StatusBadRequest, map[string]any{"errorMessages": []string{"Filter does not currently exist."}})
			return
		}
		if f.boardFilters[parts[1]] {
			writeJSON(w, http.StatusBadRequest, map[string]any{"errorMessages": []string{"The filter is used by a board."}})
			return
		}
		delete(store, parts[1])
		w.WriteHeader(http.StatusNoContent)
	case coll == "filter" && len(parts) == 2 && r.Method == http.MethodPut:
		b, ok := store[parts[1]]
		if !ok {
			notFound()
			return
		}
		for k, v := range body {
			if k != "favourite" {
				b[k] = v
			}
		}
		writeJSON(w, http.StatusOK, view(coll, parts[1], b))
	case coll == "filter" && len(parts) == 3 && parts[2] == "favourite":
		b, ok := store[parts[1]]
		if !ok {
			notFound()
			return
		}
		b["favourite"] = r.Method == http.MethodPut
		writeJSON(w, http.StatusOK, view(coll, parts[1], b))

	// --- projects: read by id, key or previous key; ids are strings on read
	case coll == "project" && len(parts) == 1 && r.Method == http.MethodPost:
		id := f.newID()
		store[id] = body
		if f.dropProjectPost {
			// Jira creates the project but the answer never arrives.
			conn, _, _ := w.(http.Hijacker).Hijack()
			_ = conn.Close()
			return
		}
		writeJSON(w, http.StatusCreated, view(coll, id, body))
	case coll == "project" && len(parts) == 2 && r.Method == http.MethodGet:
		id := f.projectID(parts[1])
		if id == "" {
			notFound()
			return
		}
		out := view(coll, id, store[id])
		out["id"] = id
		writeJSON(w, http.StatusOK, out)

	// --- components answer their project id too
	case coll == "component" && len(parts) == 2 && r.Method == http.MethodGet:
		b, ok := store[parts[1]]
		if !ok {
			notFound()
			return
		}
		out := view(coll, parts[1], b)
		n, _ := strconv.Atoi(f.projectID(b["project"].(string)))
		out["projectId"] = n
		writeJSON(w, http.StatusOK, out)

	// --- list reads by ?id= (screen schemes, issue type schemes)
	case (coll == "screenscheme" || coll == "issuetypescheme" || coll == "permissionscheme") && len(parts) == 1 && r.Method == http.MethodGet:
		id := r.URL.Query().Get("id")
		values := []any{}
		if b, ok := store[id]; ok {
			values = append(values, view(coll, id, b))
		}
		writeJSON(w, http.StatusOK, map[string]any{"values": values, "isLast": true})

	// --- issue type schemes
	case coll == "issuetypescheme" && len(parts) == 1 && r.Method == http.MethodPost:
		id := f.newID()
		ids, _ := body["issueTypeIds"].([]any)
		delete(body, "issueTypeIds")
		store[id] = body
		for _, x := range ids {
			f.schemeTypes[id] = append(f.schemeTypes[id], x.(string))
		}
		writeJSON(w, http.StatusCreated, map[string]any{"issueTypeSchemeId": id})
	case coll == "issuetypescheme" && len(parts) == 2 && parts[1] == "mapping":
		id := r.URL.Query().Get("issueTypeSchemeId")
		values := []any{}
		for _, t := range f.schemeTypes[id] {
			values = append(values, map[string]any{"issueTypeSchemeId": id, "issueTypeId": t})
		}
		writeJSON(w, http.StatusOK, map[string]any{"values": values, "isLast": true})
	case coll == "issuetypescheme" && len(parts) == 3 && parts[2] == "issuetype":
		for _, x := range body["issueTypeIds"].([]any) {
			f.schemeTypes[parts[1]] = append(f.schemeTypes[parts[1]], x.(string))
		}
		w.WriteHeader(http.StatusNoContent)
	case coll == "issuetypescheme" && len(parts) == 4 && parts[2] == "issuetype":
		types := f.schemeTypes[parts[1]]
		for i, t := range types {
			if t == parts[3] {
				f.schemeTypes[parts[1]] = append(types[:i:i], types[i+1:]...)
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		notFound()

	// --- custom field contexts
	case coll == "field" && len(parts) >= 3 && parts[2] == "context":
		f.serveContexts(w, r, parts, body)

	// --- version delete
	case coll == "version" && len(parts) == 3 && parts[2] == "removeAndSwap":
		if _, ok := store[parts[1]]; !ok {
			notFound()
			return
		}
		delete(store, parts[1])
		w.WriteHeader(http.StatusNoContent)

	// --- generic collections: POST /coll, GET|PUT|DELETE /coll/{id}
	case len(parts) == 1 && r.Method == http.MethodPost:
		id := f.newID()
		store[id] = body
		writeJSON(w, http.StatusCreated, view(coll, id, body))
	case len(parts) == 2:
		b, ok := store[parts[1]]
		if !ok {
			notFound()
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, view(coll, parts[1], b))
		case http.MethodPut:
			if msg := putError(coll, body); msg != "" {
				writeJSON(w, http.StatusBadRequest, map[string]any{"errorMessages": []string{msg}})
				return
			}
			if coll == "screenscheme" {
				// Updates send screen ids as strings; Jira answers numbers. A mapping
				// left out is kept, null removes it.
				screens, _ := b["screens"].(map[string]any)
				for k, v := range body["screens"].(map[string]any) {
					if v == nil {
						delete(screens, k)
						continue
					}
					n, _ := strconv.Atoi(v.(string))
					screens[k] = float64(n)
				}
				delete(body, "screens")
			}
			if coll == "project" && body["key"] != nil && body["key"] != b["key"] {
				f.projectAliases[b["key"].(string)] = parts[1]
			}
			// Like Jira, a field left out is kept.
			for k, v := range body {
				switch {
				case coll == "component" && k == "leadAccountId" && v == nil:
					// Jira ignores null here; "" removes the lead.
				case coll == "component" && k == "leadAccountId" && v == "",
					coll == "project" && k == "categoryId" && v == float64(-1),
					v == nil:
					delete(b, k)
				default:
					b[k] = v
				}
			}
			if coll == "field" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			writeJSON(w, http.StatusOK, view(coll, parts[1], b))
		case http.MethodDelete:
			delete(store, parts[1])
			w.WriteHeader(http.StatusNoContent)
		}
	default:
		http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
	}
}

// putError mirrors the update validation Jira does that the provider depends on.
func putError(coll string, body map[string]any) string {
	switch coll {
	case "role":
		if _, ok := body["description"]; !ok {
			return "Role name and description must be provided."
		}
	case "version":
		for _, k := range []string{"startDate", "releaseDate"} {
			if body[k] == "" {
				return "Invalid request payload. Refer to the REST API documentation and try again."
			}
		}
	}
	return ""
}

// projectID resolves a project id, key or previous key. Called with f.mu held.
func (f *fakeJira) projectID(ref string) string {
	if _, ok := f.objects["project"][ref]; ok {
		return ref
	}
	for id, b := range f.objects["project"] {
		if b["key"] == ref {
			return id
		}
	}
	return f.projectAliases[ref]
}

func (f *fakeJira) serveTabs(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any, screens map[string]map[string]any) {
	screenID := parts[1]
	if _, ok := screens[screenID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{})
		return
	}
	tabs := f.tabs[screenID]
	if tabs == nil {
		tabs = map[string]string{}
		f.tabs[screenID] = tabs
	}
	switch {
	case len(parts) == 3 && r.Method == http.MethodGet:
		out := []any{}
		for id, name := range tabs {
			n, _ := strconv.Atoi(id)
			out = append(out, map[string]any{"id": n, "name": name})
		}
		writeJSON(w, http.StatusOK, out)
	case len(parts) == 3 && r.Method == http.MethodPost:
		id := f.newID()
		tabs[id] = body["name"].(string)
		n, _ := strconv.Atoi(id)
		writeJSON(w, http.StatusOK, map[string]any{"id": n, "name": tabs[id]})
	case len(parts) == 4:
		if _, ok := tabs[parts[3]]; !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{})
			return
		}
		if r.Method == http.MethodPut {
			tabs[parts[3]] = body["name"].(string)
			writeJSON(w, http.StatusOK, map[string]any{"name": tabs[parts[3]]})
			return
		}
		delete(tabs, parts[3])
		w.WriteHeader(http.StatusNoContent)
	}
}

func (f *fakeJira) serveContexts(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any) {
	field := parts[1]
	if _, ok := f.objects["field"][field]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{})
		return
	}
	key := func(ctx string) string { return field + "/" + ctx }
	strs := func(v any) []string {
		var out []string
		for _, x := range v.([]any) {
			out = append(out, x.(string))
		}
		return out
	}
	ctxQuery := r.URL.Query().Get("contextId")
	switch {
	case len(parts) == 3 && r.Method == http.MethodPost:
		id := f.newID()
		f.contexts[key(id)] = map[string]any{"name": body["name"], "description": body["description"],
			"projectIds": strs(body["projectIds"]), "issueTypeIds": strs(body["issueTypeIds"])}
		writeJSON(w, http.StatusCreated, map[string]any{"id": id, "name": body["name"]})
	case len(parts) == 3 && r.Method == http.MethodGet:
		values := []any{}
		if c, ok := f.contexts[key(ctxQuery)]; ok {
			values = append(values, map[string]any{"id": ctxQuery, "name": c["name"], "description": c["description"]})
		}
		writeJSON(w, http.StatusOK, map[string]any{"values": values, "isLast": true})
	case len(parts) == 4 && (parts[3] == "projectmapping" || parts[3] == "issuetypemapping"):
		values := []any{}
		if c, ok := f.contexts[key(ctxQuery)]; ok {
			listKey, itemKey := "projectIds", "projectId"
			if parts[3] == "issuetypemapping" {
				listKey, itemKey = "issueTypeIds", "issueTypeId"
			}
			for _, id := range c[listKey].([]string) {
				values = append(values, map[string]any{"contextId": ctxQuery, itemKey: id})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"values": values, "isLast": true})
	default:
		c, ok := f.contexts[key(parts[3])]
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{})
			return
		}
		switch {
		case len(parts) == 4 && r.Method == http.MethodPut:
			c["name"], c["description"] = body["name"], body["description"]
		case len(parts) == 4 && r.Method == http.MethodDelete:
			delete(f.contexts, key(parts[3]))
		case len(parts) == 5 && parts[4] == "issuetype":
			c["issueTypeIds"] = append(c["issueTypeIds"].([]string), strs(body["issueTypeIds"])...)
		case len(parts) == 6 && parts[4] == "issuetype" && parts[5] == "remove":
			var keep []string
			for _, id := range c["issueTypeIds"].([]string) {
				if !slices.Contains(strs(body["issueTypeIds"]), id) {
					keep = append(keep, id)
				}
			}
			c["issueTypeIds"] = keep
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func decode(r *http.Request) map[string]any {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	return body
}

// serveJSM handles /rest/servicedeskapi. Called with f.mu held.
func (f *fakeJira) serveJSM(w http.ResponseWriter, r *http.Request, parts []string) {
	body := decode(r)
	notFound := func() { writeJSON(w, http.StatusNotFound, map[string]any{"errorMessage": "not found"}) }
	switch {
	case parts[0] == "organization" && len(parts) == 1 && r.Method == http.MethodPost:
		id := f.newID()
		f.orgs[id] = body["name"].(string)
		writeJSON(w, http.StatusCreated, map[string]any{"id": id, "name": f.orgs[id]})
	case parts[0] == "organization" && len(parts) == 2:
		name, ok := f.orgs[parts[1]]
		if !ok {
			notFound()
			return
		}
		if r.Method == http.MethodDelete {
			delete(f.orgs, parts[1])
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": parts[1], "name": name})
	case parts[0] == "servicedesk" && len(parts) == 3 && parts[2] == "organization":
		desk := parts[1]
		switch r.Method {
		case http.MethodPost:
			id := strconv.Itoa(int(body["organizationId"].(float64)))
			if !slices.Contains(f.deskOrgs[desk], id) {
				f.deskOrgs[desk] = append(f.deskOrgs[desk], id)
			}
			w.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			id := strconv.Itoa(int(body["organizationId"].(float64)))
			f.deskOrgs[desk] = slices.DeleteFunc(f.deskOrgs[desk], func(x string) bool { return x == id })
			w.WriteHeader(http.StatusNoContent)
		default:
			// Two pages, to exercise pagination.
			ids := f.deskOrgs[desk]
			start, _ := strconv.Atoi(r.URL.Query().Get("start"))
			end := min(start+1, len(ids))
			values := []any{}
			for _, id := range ids[min(start, len(ids)):end] {
				values = append(values, map[string]any{"id": id, "name": f.orgs[id]})
			}
			writeJSON(w, http.StatusOK, map[string]any{"values": values, "isLastPage": end >= len(ids)})
		}
	case parts[0] == "servicedesk" && len(parts) == 3 && parts[2] == "requesttype" && r.Method == http.MethodPost:
		id := f.newID()
		body["groupIds"] = []any{}
		f.requestTypes[parts[1]+"/"+id] = body
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "name": body["name"], "groupIds": []string{}})
	case parts[0] == "servicedesk" && len(parts) == 4 && parts[2] == "requesttype":
		key := parts[1] + "/" + parts[3]
		rt, ok := f.requestTypes[key]
		if !ok {
			notFound()
			return
		}
		if r.Method == http.MethodDelete {
			delete(f.requestTypes, key)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		out := map[string]any{"id": parts[3], "serviceDeskId": parts[1]}
		for k, v := range rt {
			out[k] = v
		}
		writeJSON(w, http.StatusOK, out)
	default:
		http.Error(w, "unexpected JSM "+r.Method+" "+r.URL.Path, http.StatusTeapot)
	}
}

// serveForms handles the Forms API. Called with f.mu held.
func (f *fakeJira) serveForms(w http.ResponseWriter, r *http.Request, parts []string) {
	body := decode(r)
	if len(parts) < 3 || parts[0] != "project" || parts[2] != "form" {
		http.Error(w, "unexpected forms "+r.URL.Path, http.StatusTeapot)
		return
	}
	if len(parts) == 3 && r.Method == http.MethodPost {
		id := "form-" + f.newID()
		f.forms[parts[1]+"/"+id] = body
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "name": "x", "lock": false, "submitted": false, "updated": "now"})
		return
	}
	key := parts[1] + "/" + parts[3]
	form, ok := f.forms[key]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{})
		return
	}
	switch r.Method {
	case http.MethodPut:
		f.forms[key] = body
		writeJSON(w, http.StatusOK, map[string]any{"id": parts[3]})
	case http.MethodDelete:
		delete(f.forms, key)
		w.WriteHeader(http.StatusOK)
	default:
		writeJSON(w, http.StatusOK, map[string]any{"id": parts[3], "updated": "now", "design": form["design"], "publish": form["publish"]})
	}
}

// serveAutomation handles the Automation API. Called with f.mu held.
func (f *fakeJira) serveAutomation(w http.ResponseWriter, r *http.Request, parts []string) {
	body := decode(r)
	if parts[0] != "rule" {
		http.Error(w, "unexpected automation "+r.URL.Path, http.StatusTeapot)
		return
	}
	if len(parts) == 1 && r.Method == http.MethodPost {
		id := "0190-" + f.newID()
		rule := body["rule"].(map[string]any)
		rule["state"] = "DISABLED" // new rules start disabled until the state call
		f.rules[id] = rule
		writeJSON(w, http.StatusCreated, map[string]any{"ruleUuid": id})
		return
	}
	rule, ok := f.rules[parts[1]]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{})
		return
	}
	switch {
	case len(parts) == 3 && parts[2] == "state":
		if f.failRuleState {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"message": "boom"})
			return
		}
		rule["state"] = body["value"]
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodPut:
		next := body["rule"].(map[string]any)
		next["state"] = rule["state"]
		f.rules[parts[1]] = next
		writeJSON(w, http.StatusOK, map[string]any{"ruleUuid": parts[1]})
	case r.Method == http.MethodDelete:
		if rule["state"] != "DISABLED" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"errors": []string{"rule must be disabled"}})
			return
		}
		delete(f.rules, parts[1])
		w.WriteHeader(http.StatusOK)
	default:
		writeJSON(w, http.StatusOK, map[string]any{"rule": rule})
	}
}
