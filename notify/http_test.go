package notify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// This file covers how doJSON classifies errors at the HTTP layer.
//
// It has its own tests because the channel adapters only deal with the platform's business codes
// (DingTalk errcode, Feishu code, Telegram ok) while doJSON classifies the **HTTP layer** for all: two
// separate lines of defense. Without this one, a gateway returning 503 would be given up as permanent
// and a 403 would be retried three times for nothing.

func replyServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestDoJSONClassifiesHTTPStatus(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		permanent bool
	}{
		{"200 is not an error", 200, false},
		{"429 rate limit is retryable", 429, false},
		{"408 request timeout is retryable", 408, false},
		{"500 server error is retryable", 500, false},
		{"502 gateway error is retryable", 502, false},
		{"503 service unavailable is retryable", 503, false},
		{"400 bad request is permanent", 400, true},
		{"401 unauthorized is permanent", 401, true},
		{"403 forbidden is permanent", 403, true},
		{"404 not found is permanent", 404, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := replyServer(t, tc.status, `{"detail":"upstream says no"}`)
			_, err := doJSON(context.Background(), "GET", srv.URL, nil, nil)
			if tc.status < 300 {
				if err != nil {
					t.Fatalf("2xx must not be an error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("other than 2xx must be an error")
			}
			if got := IsPermanent(err); got != tc.permanent {
				t.Fatalf("wrong permanent value for HTTP %d: want %v got %v (%v)",
					tc.status, tc.permanent, got, err)
			}
			// The status code must appear in the error, otherwise the user cannot tell a wrong config
			// from a peer that is down.
			// The number is asserted instead of Go's StatusText because it is the stable,
			// language-independent part.
			if !strings.Contains(err.Error(), strconv.Itoa(tc.status)) {
				t.Errorf("the error must carry HTTP status %d, got %v", tc.status, err)
			}
		})
	}
}

// TestDoJSONIncludesResponseSnippet covers snippet: the peer's explanation must come back, otherwise
// the user only knows that it failed.
func TestDoJSONIncludesResponseSnippet(t *testing.T) {
	srv := replyServer(t, 400, `{"error":"invalid webhook token"}`)
	_, err := doJSON(context.Background(), "GET", srv.URL, nil, nil)
	if err == nil {
		t.Fatal("want an error")
	}
	if !strings.Contains(err.Error(), "invalid webhook token") {
		t.Errorf("the error must carry the explanation of the peer, got %v", err)
	}
}

// TestDoJSONSnippetIsSingleLineAndBounded constrains the snippet: the peer's response goes to the
// last_error column and the frontend table, where several lines or a huge text would break things.
func TestDoJSONSnippetIsSingleLineAndBounded(t *testing.T) {
	// A response with line breaks, tabs and 5000 characters.
	long := strings.Repeat("x", 5000)
	srv := replyServer(t, 500, "line1\nline2\r\n\tline3 "+long)
	_, err := doJSON(context.Background(), "GET", srv.URL, nil, nil)
	if err == nil {
		t.Fatal("want an error")
	}
	msg := err.Error()
	if strings.ContainsAny(msg, "\r\n\t") {
		t.Errorf("the error must be a single line, got %q", msg)
	}
	// snippet has at most 200 characters + a fixed prefix, far less than the original response.
	if len(msg) > 400 {
		t.Errorf("the error is too long (%d bytes) and must be cut by snippet: %q", len(msg), msg)
	}
}

// TestDoJSONRejectsOversizedResponse checks that reading is limited: a huge response must not be
// loaded whole (each history row stores a last_error).
func TestDoJSONRejectsOversizedResponse(t *testing.T) {
	huge := strings.Repeat("A", 1<<20) // 1 MiB
	srv := replyServer(t, 400, huge)
	_, err := doJSON(context.Background(), "GET", srv.URL, nil, nil)
	if err == nil {
		t.Fatal("want an error")
	}
	if len(err.Error()) > 400 {
		t.Errorf("a huge response must be read with a limit and cut, error length %d", len(err.Error()))
	}
}
