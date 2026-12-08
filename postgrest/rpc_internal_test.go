package postgrest

import (
	"net/http"
	"testing"

	"github.com/supabase/supabase-go/postgrest/internal/exchange"
)

// The tests in this file substitute internal/exchange's RetrySleep seam through
// stubRetrySleep, so they must not call t.Parallel.

// TestRPCPostModesAreNeverRetried proves every POST-verb function call is sent
// exactly once even with retries forced on, because only GET and HEAD are
// retryable: the rows, value and void shapes all ride a POST.
func TestRPCPostModesAreNeverRetried(t *testing.T) {
	testCases := []struct {
		name   string
		invoke func(t *testing.T, client *Client) error
	}{
		{
			name: "Rows through Collect",
			invoke: func(t *testing.T, client *Client) error {
				_, _, err := Collect(t.Context(), client, RPC[map[string]any]("f").Rows(), WithRetry(true))
				return err
			},
		},
		{
			name: "Value through CollectRaw",
			invoke: func(t *testing.T, client *Client) error {
				_, _, err := CollectRaw(t.Context(), client, RPC[int]("f").Value(), WithRetry(true))
				return err
			},
		},
		{
			name: "Void through Execute",
			invoke: func(t *testing.T, client *Client) error {
				_, err := Execute(t.Context(), client, RPCVoid("f"), WithRetry(true))
				return err
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			stubRetrySleep(t)
			server, retryCounts := scriptedServer(t, scriptedResponse{status: http.StatusServiceUnavailable})
			client := newRetryTestClient(t, server.URL)

			if err := testCase.invoke(t, client); err == nil {
				t.Fatal("call succeeded, want an error")
			}
			if got := len(*retryCounts); got != 1 {
				t.Errorf("requests = %d, want 1 (a POST call is never retried, even with WithRetry(true))", got)
			}
		})
	}
}

// TestRPCReadOnlyModesAreRetried proves that [Client] retries the read-only
// rows and value forms of a function call made without arguments, each sent as
// a GET. Against a server that answers every request with HTTP 503, with
// retries enabled by [WithRetry], each is sent once and then re-sent
// [exchange.MaximumRetries] times before it fails.
func TestRPCReadOnlyModesAreRetried(t *testing.T) {
	testCases := []struct {
		name   string
		invoke func(t *testing.T, client *Client) error
	}{
		{
			name: "Rows ReadOnly through Collect",
			invoke: func(t *testing.T, client *Client) error {
				_, _, err := Collect(t.Context(), client, RPC[map[string]any]("f").Rows().ReadOnly(), WithRetry(true))
				return err
			},
		},
		{
			name: "Value ReadOnly through CollectRaw",
			invoke: func(t *testing.T, client *Client) error {
				_, _, err := CollectRaw(t.Context(), client, RPC[int]("f").Value().ReadOnly(), WithRetry(true))
				return err
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			stubRetrySleep(t)
			server, retryCounts := scriptedServer(t, scriptedResponse{status: http.StatusServiceUnavailable})
			client := newRetryTestClient(t, server.URL)

			if err := testCase.invoke(t, client); err == nil {
				t.Fatal("call succeeded, want an error")
			}
			if got := len(*retryCounts); got != 1+exchange.MaximumRetries {
				t.Errorf("requests = %d, want %d (a read-only GET call retries)", got, 1+exchange.MaximumRetries)
			}
		})
	}
}

// TestRPCReadOnlyNullArgumentRetries pins how many requests a read-only call
// holding a null argument sends to a server that answers every request with
// HTTP 503, with retries enabled by [WithRetry]. The call is a GET, which
// [Client] retries on a 503. So it is sent once and then re-sent
// [exchange.MaximumRetries] times before it fails.
func TestRPCReadOnlyNullArgumentRetries(t *testing.T) {
	stubRetrySleep(t)
	server, retryCounts := scriptedServer(t, scriptedResponse{status: http.StatusServiceUnavailable})
	client := newRetryTestClient(t, server.URL)

	_, _, err := CollectRaw(
		t.Context(),
		client,
		RPC[int]("f").Arguments(map[string]any{"name": nil}).Value().ReadOnly(),
		WithRetry(true),
	)
	if err == nil {
		t.Fatal("call succeeded, want an error")
	}
	if got := len(*retryCounts); got != 1+exchange.MaximumRetries {
		t.Errorf("requests = %d, want %d (the call is a GET, which retries)", got, 1+exchange.MaximumRetries)
	}
}
