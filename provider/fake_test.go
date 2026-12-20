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
}

// numeric collections answer ids as JSON numbers, like Jira does.
var numericIDs = map[string]bool{"project": true, "role": true, "screens": true, "screenscheme": true, "permissionscheme": true}

func newFakeJira(t *testing.T) (*fakeJira, string) {
	t.Helper()
	f := &fakeJira{nextID: 10000, objects: map[string]map[string]map[string]any{}, tabs: map[string]map[string]string{},
		schemeTypes: map[string][]string{}, contexts: map[string]map[string]any{}, taskPolls: map[string]int{}}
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
		if f.taskPolls[parts[1]] >= 2 {
			status = "COMPLETE"
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": parts[1], "status": status})
	case coll == "priority" && len(parts) == 2 && r.Method == http.MethodDelete:
		if _, ok := store[parts[1]]; !ok {
			notFound()
			return
		}
		delete(store, parts[1])
		task := f.newID()
		w.Header().Set("Location", "/rest/api/3/task/"+task)
		writeJSON(w, http.StatusSeeOther, map[string]any{"id": task, "status": "ENQUEUED"})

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
			if coll == "screenscheme" {
				// Updates send screen ids as strings; Jira answers numbers.
				for k, v := range body["screens"].(map[string]any) {
					n, _ := strconv.Atoi(v.(string))
					body["screens"].(map[string]any)[k] = float64(n)
				}
			}
			for k, v := range body {
				b[k] = v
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
