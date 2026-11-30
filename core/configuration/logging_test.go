package configuration_test

import (
	"bufio"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/supabase/supabase-go/core"
	"github.com/supabase/supabase-go/core/configuration"
)

// capturingHandler retains every record it handles, so tests can assert on
// emission count, level, message and attributes.
type capturingHandler struct {
	records []slog.Record
}

func (*capturingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *capturingHandler) Handle(_ context.Context, record slog.Record) error {
	h.records = append(h.records, record)
	return nil
}

func (h *capturingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

func (h *capturingHandler) WithGroup(string) slog.Handler { return h }

// attributesOf flattens a record into key-to-rendered-value form.
func attributesOf(record slog.Record) map[string]string {
	attributes := make(map[string]string, record.NumAttrs())
	record.Attrs(func(attribute slog.Attr) bool {
		attributes[attribute.Key] = attribute.Value.String()
		return true
	})
	return attributes
}

func TestWithLoggerEmitsOneDebugLogPerRequest(t *testing.T) {
	server, _ := recordingServer(t)
	handler := &capturingHandler{}
	projectConfiguration, err := configuration.New(core.ModulePathRoot, server.URL, "API_KEY",
		configuration.WithLogger(slog.New(handler)))
	if err != nil {
		t.Fatalf("configuration.New: %v", err)
	}

	requestURL := server.URL + "/rest/v1/instruments?select=name,secret_column"
	sendGet(t, projectConfiguration.HTTPClient(), requestURL, nil)
	sendGet(t, projectConfiguration.HTTPClient(), requestURL, nil)

	if len(handler.records) != 2 {
		t.Fatalf("emissions = %d, want exactly one per request", len(handler.records))
	}
	record := handler.records[0]
	if record.Level != slog.LevelDebug {
		t.Errorf("level = %v, want %v", record.Level, slog.LevelDebug)
	}
	if record.Message != "supabase: request completed" {
		t.Errorf("message = %q, want %q", record.Message, "supabase: request completed")
	}

	attributes := attributesOf(record)
	for _, key := range []string{"method", "host", "path", "status", "duration"} {
		if _, present := attributes[key]; !present {
			t.Errorf("attribute %q missing from the emission", key)
		}
	}
	if len(attributes) != 5 {
		t.Errorf("attribute count = %d (%v), want 5", len(attributes), attributes)
	}
	if attributes["path"] != "/rest/v1/instruments" {
		t.Errorf("path = %q, want %q", attributes["path"], "/rest/v1/instruments")
	}
	if attributes["status"] != "200" {
		t.Errorf("status = %q, want %q", attributes["status"], "200")
	}
	for key, value := range attributes {
		if strings.Contains(value, "API_KEY") || strings.Contains(value, "secret_column") {
			t.Errorf("attribute %s = %q leaks a credential or query string", key, value)
		}
	}
}

// errBrokenWire stands in for a network-level transport failure.
var errBrokenWire = errors.New("broken wire")

// failingTransport fails every round trip with err.
type failingTransport struct {
	err error
}

func (tr failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, tr.err
}

// TestWithLoggerLogsTransportFailure pins a defect in the record the transport
// writes for a round trip that fails. Whatever the kind of failure, the
// record's error attribute holds the failure's own text. The SDK did not
// write that text, and it can hold what the SDK says it never logs, as the
// last case's does.
func TestWithLoggerLogsTransportFailure(t *testing.T) {
	expired, cancelExpired := context.WithDeadline(t.Context(), time.Now().Add(-time.Minute))
	defer cancelExpired()
	shuttingDown := errors.New("shutting down")
	canceled, cancel := context.WithCancelCause(t.Context())
	cancel(shuttingDown)
	// Go's response parser quotes a status line that does not parse. This one
	// holds a token.
	_, malformedStatus := http.ReadResponse(bufio.NewReader(strings.NewReader("HTTP/1.1 200/?access_token=USER_ACCESS_TOKEN\r\n\r\n")), nil)
	if malformedStatus == nil {
		t.Fatal("http.ReadResponse parsed the status line, want it to fail")
	}

	testCases := []struct {
		name      string
		ctx       context.Context
		failure   error
		wantError string
	}{
		// When the Timeout of an http.Client passes, the request can fail with
		// this error, which reports no timeout. The deadline the client set on
		// the request's context has passed.
		{name: "deadline passed", ctx: expired, failure: errors.New("net/http: request canceled"), wantError: "net/http: request canceled"},
		{name: "transport timeout", ctx: t.Context(), failure: &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}, wantError: "dial tcp: i/o timeout"},
		// A context canceled with a cause fails its request with that cause.
		{name: "context canceled", ctx: canceled, failure: shuttingDown, wantError: "shutting down"},
		{name: "malformed status line", ctx: t.Context(), failure: malformedStatus, wantError: `malformed HTTP status code "200/?access_token=USER_ACCESS_TOKEN"`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			handler := &capturingHandler{}
			projectConfiguration, err := configuration.New(core.ModulePathRoot, "https://PROJECT_ID.supabase.co", "API_KEY",
				configuration.WithHTTPClient(&http.Client{Transport: failingTransport{err: testCase.failure}}),
				configuration.WithLogger(slog.New(handler)))
			if err != nil {
				t.Fatalf("configuration.New: %v", err)
			}

			request, err := http.NewRequestWithContext(testCase.ctx, http.MethodGet, "https://PROJECT_ID.supabase.co/rest/v1/instruments", nil)
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			if _, err := projectConfiguration.HTTPClient().Do(request); !errors.Is(err, testCase.failure) {
				t.Fatalf("Do error = %v, want the transport failure to reach the caller", err)
			}

			if len(handler.records) != 1 {
				t.Fatalf("emissions = %d, want 1", len(handler.records))
			}
			record := handler.records[0]
			if record.Message != "supabase: request failed" {
				t.Errorf("message = %q, want %q", record.Message, "supabase: request failed")
			}
			attributes := attributesOf(record)
			if attributes["error"] != testCase.wantError {
				t.Errorf("error attribute = %q, want %q", attributes["error"], testCase.wantError)
			}
			if _, present := attributes["status"]; present {
				t.Errorf("status attribute = %q, want it absent when no response arrived", attributes["status"])
			}
		})
	}
}

// disabledHandler reports every level disabled and fails the test if an
// emission reaches Handle anyway, pinning the transport's Enabled guard: a
// logger that filters out debug costs no attribute construction.
type disabledHandler struct {
	t *testing.T
}

func (disabledHandler) Enabled(context.Context, slog.Level) bool { return false }

func (h disabledHandler) Handle(context.Context, slog.Record) error {
	h.t.Error("Handle invoked although Enabled reported false")
	return nil
}

func (h disabledHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

func (h disabledHandler) WithGroup(string) slog.Handler { return h }

func TestLoggingSkippedWhenLevelDisabled(t *testing.T) {
	server, _ := recordingServer(t)
	projectConfiguration, err := configuration.New(core.ModulePathRoot, server.URL, "API_KEY",
		configuration.WithLogger(slog.New(disabledHandler{t: t})))
	if err != nil {
		t.Fatalf("configuration.New: %v", err)
	}
	sendGet(t, projectConfiguration.HTTPClient(), server.URL, nil)
}

func TestLoggerReturnsTheConfiguredLogger(t *testing.T) {
	logger := slog.New(&capturingHandler{})
	projectConfiguration, err := configuration.New(core.ModulePathRoot, "https://PROJECT_ID.supabase.co", "API_KEY",
		configuration.WithLogger(logger))
	if err != nil {
		t.Fatalf("configuration.New: %v", err)
	}
	if projectConfiguration.Logger() != logger {
		t.Errorf("Logger() = %v, want the logger WithLogger set", projectConfiguration.Logger())
	}

	projectConfiguration, err = configuration.New(core.ModulePathRoot, "https://PROJECT_ID.supabase.co", "API_KEY")
	if err != nil {
		t.Fatalf("configuration.New: %v", err)
	}
	if got := projectConfiguration.Logger(); got == nil || got.Enabled(context.Background(), slog.LevelError) {
		t.Errorf("Logger() without WithLogger = %v, want one that discards everything", got)
	}
}

func TestWithLoggerNilIgnored(t *testing.T) {
	server, _ := recordingServer(t)
	projectConfiguration, err := configuration.New(core.ModulePathRoot, server.URL, "API_KEY",
		configuration.WithLogger(nil))
	if err != nil {
		t.Fatalf("configuration.New: %v", err)
	}
	// The discard default stays in place, so the request must succeed silently.
	sendGet(t, projectConfiguration.HTTPClient(), server.URL, nil)
}
