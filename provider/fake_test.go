package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
}

// numeric collections answer ids as JSON numbers, like Jira does.
var numericIDs = map[string]bool{"project": true, "role": true, "screens": true}

func newFakeJira(t *testing.T) (*fakeJira, string) {
	t.Helper()
	f := &fakeJira{nextID: 10000, objects: map[string]map[string]map[string]any{}, tabs: map[string]map[string]string{}}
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
