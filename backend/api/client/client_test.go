package client

import (
	"io"
	"net/http"
	"net/url"
	"project/backend/api/client/opts"
	"project/backend/api/enum"
	"project/backend/api/model"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type trackedBody struct {
	io.Reader
	closed bool
}

func TestRequestEscapesUsernameAsOnePathSegment(t *testing.T) {
	mode := enum.GameModeMania
	key := enum.UserKeyUsername
	for _, name := range []string{"space name", "a/b?admin=true#fragment", "percent%name", "日本語", "a+b"} {
		t.Run(name, func(t *testing.T) {
			token := model.SensitiveString("test")
			req, err := buildRequest(enum.EndpointGetUser, &token, http.MethodGet, opts.GetUserOpts{Username: name, Mode: &mode, Key: &key})
			if err != nil {
				t.Fatal(err)
			}
			want := "/api/v2/users/" + url.PathEscape(name) + "/mania"
			if req.URL.EscapedPath() != want {
				t.Fatalf("got path %s, want %s", req.URL.EscapedPath(), want)
			}
			if req.URL.Fragment != "" || req.URL.RawQuery != "key=username" {
				t.Fatal("username changed query or fragment")
			}
		})
	}
}

func TestOversizedResponsesAreRejectedAndClosed(t *testing.T) {
	for _, login := range []bool{true, false} {
		limit := 8 << 20
		if login {
			limit = 64 << 10
		}
		body := &trackedBody{Reader: strings.NewReader(strings.Repeat(" ", limit+1))}
		c := &OsuClient{token: model.Token{AccessToken: "test"}, loginExpiration: time.Now().Unix() + 3600, httpClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return &http.Response{StatusCode: 200, Body: body}, nil })}}
		var err error
		if login {
			err = c.login()
		} else {
			_, err = c.getReq(enum.EndpointGetUser, opts.GetUserOpts{Username: "demo"})
		}
		if err == nil || !strings.Contains(err.Error(), "INVALID_RESPONSE") {
			t.Fatalf("expected bounded response error, got %v", err)
		}
		if !body.closed {
			t.Fatal("oversized response was not closed")
		}
	}
}

func (b *trackedBody) Close() error { b.closed = true; return nil }

func TestLoginRejectsErrorStatusesAndMissingTokens(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"rejected", 401, `{"error":"invalid_client"}`, "AUTH_INVALID"},
		{"rate limited", 429, `{}`, "RATE_LIMITED"},
		{"server failure", 503, `{}`, "SERVICE_UNAVAILABLE"},
		{"no token", 200, `{"expires_in":3600}`, "AUTH_INVALID"},
		{"invalid JSON", 200, `not json`, "INVALID_RESPONSE"},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := &trackedBody{Reader: strings.NewReader(test.body)}
			c := &OsuClient{httpClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: test.status, Body: body}, nil
			})}}
			err := c.login()
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected %s, got %v", test.want, err)
			}
			if !body.closed {
				t.Fatal("response was not closed")
			}
			if c.token.AccessToken.GetActualValue() != "" {
				t.Fatal("failed login installed a token")
			}
		})
	}
}
func TestFailedProfileResponseClosesBody(t *testing.T) {
	body := &trackedBody{Reader: strings.NewReader(`{}`)}
	c := &OsuClient{token: model.Token{AccessToken: model.SensitiveString("test")}, loginExpiration: time.Now().Unix() + 3600, httpClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return &http.Response{StatusCode: 404, Body: body}, nil })}}
	if _, err := c.doReq("GET", enum.EndpointGetUser, opts.GetUserOpts{Username: "demo"}); err == nil || !strings.Contains(err.Error(), "NOT_FOUND") {
		t.Fatalf("unexpected error %v", err)
	}
	if !body.closed {
		t.Fatal("error response leaked its body")
	}
}
