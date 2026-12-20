// Package jira is a small Jira Cloud REST API v3 client used by the provider.
package jira

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client calls the Jira Cloud REST API with basic auth (account email + API token).
type Client struct {
	// BaseURL is the site URL, for example https://example.atlassian.net.
	BaseURL string
	Email   string
	Token   string
	HTTP    *http.Client
	// MaxRetries bounds retries on HTTP 429 and 503. Zero means no retry.
	MaxRetries int
	// Sleep waits between retries; tests replace it.
	Sleep func(ctx context.Context, d time.Duration) error
	// UserAgent is sent on every request.
	UserAgent string
	// TaskPoll is the interval between polls of an asynchronous task.
	TaskPoll time.Duration
}

// New returns a client with sensible defaults.
func New(baseURL, email, token, userAgent string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Email:   email,
		Token:   token,
		HTTP: &http.Client{
			Timeout: 60 * time.Second,
			// Async operations answer 303 with a task link; DoTask follows it itself.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		TaskPoll:   time.Second,
		MaxRetries: 5,
		Sleep:      sleepCtx,
		UserAgent:  userAgent,
	}
}

// APIError is a non-2xx answer from Jira.
type APIError struct {
	Method string
	Path   string
	Status int
	Body   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("jira %s %s: HTTP %d: %s", e.Method, e.Path, e.Status, strings.TrimSpace(e.Body))
}

// IsNotFound reports whether err is a Jira 404.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound
}

// Do sends one request. in is JSON-encoded when non-nil; out is decoded when non-nil
// and the response has a body. Paths are relative to /rest/api/3.
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, in, out any) error {
	status, _, body, err := c.send(ctx, method, path, query, in)
	if err != nil {
		return err
	}
	if status < 200 || status > 299 {
		return &APIError{Method: method, Path: path, Status: status, Body: string(body)}
	}
	if out != nil && len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("decode %s %s: %w", method, path, err)
		}
	}
	return nil
}

// send performs the request with retries and returns the final status, headers and body.
func (c *Client) send(ctx context.Context, method, path string, query url.Values, in any) (int, http.Header, []byte, error) {
	var payload []byte
	if in != nil {
		var err error
		if payload, err = json.Marshal(in); err != nil {
			return 0, nil, nil, fmt.Errorf("encode %s %s: %w", method, path, err)
		}
	}
	target := c.BaseURL + "/rest/api/3" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(payload))
		if err != nil {
			return 0, nil, nil, err
		}
		req.SetBasicAuth(c.Email, c.Token)
		req.Header.Set("Accept", "application/json")
		if in != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if c.UserAgent != "" {
			req.Header.Set("User-Agent", c.UserAgent)
		}

		resp, err := c.HTTP.Do(req)
		if err != nil {
			return 0, nil, nil, fmt.Errorf("jira %s %s: %w", method, path, err)
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			return 0, nil, nil, fmt.Errorf("jira %s %s: read body: %w", method, path, err)
		}

		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable
		if retryable && attempt < c.MaxRetries {
			if err := c.Sleep(ctx, retryDelay(resp.Header.Get("Retry-After"), attempt)); err != nil {
				return 0, nil, nil, err
			}
			continue
		}
		return resp.StatusCode, resp.Header, body, nil
	}
}

// Task is Jira's progress record for an asynchronous operation.
type Task struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

// DoTask sends a request whose operation Jira may run asynchronously. A 303 answer
// (or a task body) is polled through GET /task/{id} until the task ends. A plain 2xx
// answer means Jira finished synchronously.
func (c *Client) DoTask(ctx context.Context, method, path string, query url.Values, in any) error {
	status, header, body, err := c.send(ctx, method, path, query, in)
	if err != nil {
		return err
	}
	if status != http.StatusSeeOther && (status < 200 || status > 299) {
		return &APIError{Method: method, Path: path, Status: status, Body: string(body)}
	}
	taskID := taskIDFromLocation(header.Get("Location"))
	if taskID == "" {
		var task Task
		if json.Unmarshal(body, &task) == nil && task.Status != "" {
			taskID = task.ID
		}
	}
	if taskID == "" {
		if status == http.StatusSeeOther {
			return fmt.Errorf("jira %s %s: 303 without a task link", method, path)
		}
		return nil
	}
	for {
		var task Task
		if err := c.Do(ctx, http.MethodGet, "/task/"+url.PathEscape(taskID), nil, nil, &task); err != nil {
			return fmt.Errorf("jira %s %s: poll task %s: %w", method, path, taskID, err)
		}
		switch task.Status {
		case "COMPLETE":
			return nil
		case "FAILED", "CANCELLED", "CANCEL_REQUESTED", "DEAD":
			return fmt.Errorf("jira %s %s: task %s ended %s: %s", method, path, taskID, task.Status, task.Message)
		}
		if err := c.Sleep(ctx, c.TaskPoll); err != nil {
			return err
		}
	}
}

func taskIDFromLocation(location string) string {
	i := strings.LastIndex(location, "/task/")
	if i < 0 {
		return ""
	}
	return strings.Trim(location[i+len("/task/"):], "/")
}

// Page is one page of a Jira "PageBean" list.
type Page[T any] struct {
	Values []T  `json:"values"`
	IsLast bool `json:"isLast"`
	Total  int  `json:"total"`
}

// All reads every page of a paginated list.
func All[T any](ctx context.Context, c *Client, path string, query url.Values) ([]T, error) {
	var all []T
	q := url.Values{}
	for k, v := range query {
		q[k] = v
	}
	for start := 0; ; {
		q.Set("startAt", strconv.Itoa(start))
		q.Set("maxResults", "50")
		var page Page[T]
		if err := c.Do(ctx, http.MethodGet, path, q, nil, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Values...)
		start += len(page.Values)
		if page.IsLast || len(page.Values) == 0 || (page.Total > 0 && start >= page.Total) {
			return all, nil
		}
	}
}

// retryDelay honours Retry-After (seconds) and otherwise backs off 1s, 2s, 4s… capped at 30s.
func retryDelay(header string, attempt int) time.Duration {
	if s, err := strconv.Atoi(strings.TrimSpace(header)); err == nil && s >= 0 {
		return time.Duration(s) * time.Second
	}
	d := time.Second << attempt
	if d > 30*time.Second || d <= 0 {
		d = 30 * time.Second
	}
	return d
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
