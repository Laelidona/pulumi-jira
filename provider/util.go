package provider

import (
	"errors"

	"github.com/Laelidona/pulumi-jira/internal/jira"
)

// refreshed returns the remote value for an optional input, but keeps an unset input
// unset when the remote side holds the zero value, so refresh does not invent a diff.
func refreshed[T comparable](prev *T, remote T) *T {
	var zero T
	if prev == nil && remote == zero {
		return nil
	}
	return &remote
}

// isGone reports whether a read error means the object no longer exists.
func isGone(err error, extraStatuses ...int) bool {
	if jira.IsNotFound(err) {
		return true
	}
	var apiErr *jira.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	for _, s := range extraStatuses {
		if apiErr.Status == s {
			return true
		}
	}
	return false
}

// user is the part of a Jira user object the provider reads.
type user struct {
	AccountID string `json:"accountId"`
}

func accountID(u *user) string {
	if u == nil {
		return ""
	}
	return u.AccountID
}
