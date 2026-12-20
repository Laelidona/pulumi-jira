package jira

import (
	"context"
	"net/http"
	"net/http/httptest"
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
