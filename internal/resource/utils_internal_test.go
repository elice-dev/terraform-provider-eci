package resource

import (
	"errors"
	"terraform-provider-eci/internal/api"
	"testing"
	"time"
)

func TestWaitStatus_BacksOffOnErrors(t *testing.T) {
	var sleeps int
	sleep = func(time.Duration) { sleeps++ }
	t.Cleanup(func() { sleep = time.Sleep })

	calls := 0
	ready := "ready"
	status, diags := waitStatus(func() (*string, error) {
		calls++
		if calls <= 2 {
			return nil, errors.New("503 service unavailable")
		}
		return &ready, nil
	}, []string{"ready"}, 5)

	if diags.HasError() || status == nil || *status != "ready" {
		t.Fatalf("status = %v, diags = %v", status, diags)
	}
	if sleeps != 2 {
		t.Errorf("sleeps = %d, want 2 (one per failed poll)", sleeps)
	}
}

func TestWaitStatus_StopsOnClientErrors(t *testing.T) {
	sleep = func(time.Duration) {}
	t.Cleanup(func() { sleep = time.Sleep })

	code := "not_found"
	cases := []struct {
		name      string
		err       error
		wantCalls int
	}{
		{"forbidden", &api.APIError{HttpCode: 403}, 1},
		{"not found", &api.APIError{HttpCode: 409, Code: &code}, 1},
		{"rate limited", &api.APIError{HttpCode: 429}, 5},
		{"server error", &api.APIError{HttpCode: 502}, 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			_, diags := waitStatus(func() (*string, error) {
				calls++
				return nil, tc.err
			}, []string{"ready"}, 5)

			if !diags.HasError() {
				t.Error("expected an error")
			}
			if calls != tc.wantCalls {
				t.Errorf("calls = %d, want %d", calls, tc.wantCalls)
			}
		})
	}
}

func TestIsNotFound(t *testing.T) {
	notFound, unexpected := "not_found", "unexpected_status"
	cases := []struct {
		err  error
		want bool
	}{
		{&api.APIError{HttpCode: 404}, true},
		{&api.APIError{HttpCode: 409, Code: &notFound}, true},
		{&api.APIError{HttpCode: 409, Code: &unexpected}, false},
		{errors.New("connection reset"), false},
		{nil, false},
	}
	for _, tc := range cases {
		if got := isNotFound(tc.err); got != tc.want {
			t.Errorf("isNotFound(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}
