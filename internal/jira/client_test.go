package jira

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func newTestClient(t *testing.T, h http.HandlerFunc) (*Client, *[]time.Duration) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := New(srv.URL, "bot@example.com", "secret", "pulumi-jira/test")
	var slept []time.Duration
	c.Sleep = func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		return nil
	}
	return c, &slept
}

func TestDoSendsAuthAndDecodes(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "bot@example.com" || pass != "secret" {
			t.Errorf("basic auth = %q %q %v", user, pass, ok)
		}
		if r.URL.Path != "/rest/api/3/projectCategory/10" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"id":"10","name":"Ops"}`))
	})
	var out struct{ ID, Name string }
	if err := c.Do(context.Background(), http.MethodGet, "/projectCategory/10", nil, nil, &out); err != nil {
		t.Fatal(err)
	}
	if out.ID != "10" || out.Name != "Ops" {
		t.Fatalf("decoded %+v", out)
	}
}

func TestDoRetriesOn429WithRetryAfter(t *testing.T) {
	calls := 0
	c, slept := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls < 3 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if err := c.Do(context.Background(), http.MethodDelete, "/role/1", nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if calls != 3 || len(*slept) != 2 || (*slept)[0] != 2*time.Second {
		t.Fatalf("calls=%d slept=%v", calls, *slept)
	}
}

func TestDoGivesUpAfterMaxRetries(t *testing.T) {
	c, slept := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	c.MaxRetries = 2
	err := c.Do(context.Background(), http.MethodGet, "/x", nil, nil, nil)
	if err == nil || len(*slept) != 2 {
		t.Fatalf("err=%v slept=%v", err, *slept)
	}
	if (*slept)[1] != 2*time.Second {
		t.Fatalf("backoff = %v", *slept)
	}
}

func TestIsNotFound(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"errorMessages":["gone"]}`, http.StatusNotFound)
	})
	err := c.Do(context.Background(), http.MethodGet, "/filter/1", nil, nil, nil)
	if !IsNotFound(err) {
		t.Fatalf("IsNotFound(%v) = false", err)
	}
}

func TestDoTaskPollsUntilComplete(t *testing.T) {
	polls := 0
	c, slept := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodDelete && r.URL.Path == "/rest/api/3/priority/3":
			w.Header().Set("Location", "https://site/rest/api/3/task/42")
			w.WriteHeader(http.StatusSeeOther)
		case r.URL.Path == "/rest/api/3/task/42":
			polls++
			status := "RUNNING"
			if polls == 3 {
				status = "COMPLETE"
			}
			_, _ = w.Write([]byte(`{"id":"42","status":"` + status + `"}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})
	if err := c.DoTask(context.Background(), http.MethodDelete, "/priority/3", nil, nil); err != nil {
		t.Fatal(err)
	}
	if polls != 3 || len(*slept) != 2 {
		t.Fatalf("polls=%d slept=%v", polls, *slept)
	}
}

func TestDoTaskReportsFailedTask(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/api/3/task/7" {
			_, _ = w.Write([]byte(`{"id":"7","status":"FAILED","message":"in use"}`))
			return
		}
		w.Header().Set("Location", "/rest/api/3/task/7")
		w.WriteHeader(http.StatusSeeOther)
	})
	err := c.DoTask(context.Background(), http.MethodDelete, "/priority/3", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "FAILED: in use") {
		t.Fatalf("err = %v", err)
	}
}

func TestDoTaskSynchronousAnswer(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	if err := c.DoTask(context.Background(), http.MethodDelete, "/priority/3", nil, nil); err != nil {
		t.Fatal(err)
	}
}

func TestAllReadsEveryPage(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		start := r.URL.Query().Get("startAt")
		if r.URL.Query().Get("issueTypeSchemeId") != "9" {
			t.Errorf("query lost: %s", r.URL.RawQuery)
		}
		if start == "0" {
			_, _ = w.Write([]byte(`{"values":[{"id":"a"},{"id":"b"}],"isLast":false}`))
			return
		}
		_, _ = w.Write([]byte(`{"values":[{"id":"c"}],"isLast":true}`))
	})
	got, err := All[struct{ ID string }](context.Background(), c, "/issuetypescheme/mapping", url.Values{"issueTypeSchemeId": {"9"}})
	if err != nil || len(got) != 3 || got[2].ID != "c" {
		t.Fatalf("got %+v err %v", got, err)
	}
}

func TestDoTaskFollowsNestedTask(t *testing.T) {
	polls := 0
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/api/3/task/9" {
			polls++
			_, _ = w.Write([]byte(`{"id":"9","status":"COMPLETE"}`))
			return
		}
		// PUT /priorityscheme/{id} answers 202 with the task inside.
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"priorityScheme":{"id":"1"},"task":{"id":"9","self":"https://site/rest/api/3/task/9","status":"ENQUEUED"}}`))
	})
	if err := c.DoTask(context.Background(), http.MethodPut, "/priorityscheme/1", nil, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if polls != 1 {
		t.Fatalf("polls = %d, want the nested task polled", polls)
	}
}

func TestDoTaskGivesUpAfterTimeout(t *testing.T) {
	c, slept := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/api/3/task/5" {
			_, _ = w.Write([]byte(`{"id":"5","status":"RUNNING"}`))
			return
		}
		w.Header().Set("Location", "/rest/api/3/task/5")
		w.WriteHeader(http.StatusSeeOther)
	})
	c.TaskTimeout = 10 * time.Second
	err := c.DoTask(context.Background(), http.MethodDelete, "/priority/3", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "still RUNNING") {
		t.Fatalf("err = %v", err)
	}
	if len(*slept) != 9 {
		t.Fatalf("slept %d times, want 9", len(*slept))
	}
}
