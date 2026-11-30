// Package transport provides the authenticating HTTP pipeline that other
// Supabase domain modules are built on.
package transport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/supabase/supabase-go/core"
	"github.com/supabase/supabase-go/core/internal/telemetry"
)

// maximumRedirects is how many redirects a client follows within the origin
// of a request when it sets no redirect policy of its own.
const maximumRedirects = 10

// transport is an http.RoundTripper that injects Supabase authentication and
// global headers into every outgoing request. It honors the RoundTripper
// contract: it never mutates the caller's request, operating on a clone instead.
type transport struct {
	base                         http.RoundTripper
	apiKey                       string
	headers                      http.Header
	clientInformationHeaderValue string
	logger                       *slog.Logger
}

// WrapClient returns a copy of client whose transport injects the project API
// key header, the supplied global headers and, unless the application set
// one, the X-Client-Info header that identifies entryModulePath, and writes
// one debug log emission per round trip through logger. Its redirect policy is
// client's own, confined by sameOriginRedirects to the origin of each
// request. It returns a redirect whose Location header does not parse as a
// URL as the redirect response itself, without that header. The input client
// is never mutated, so sharing [http.DefaultClient] remains safe.
//
// entryModulePath must be one of the following, with its module linked into
// the build, otherwise this function panics:
//   - [core.ModulePathRoot]
//   - [core.ModulePathPostgrest]
//   - [core.ModulePathAuth]
func WrapClient(entryModulePath core.ModulePath, client *http.Client, apiKey string, headers http.Header, logger *slog.Logger) *http.Client {
	if client == nil {
		client = http.DefaultClient
	}
	base := client.Transport
	if base == nil {
		base = http.DefaultTransport
	}

	clone := *client
	clone.Transport = &transport{
		base:                         base,
		apiKey:                       apiKey,
		headers:                      headers.Clone(),
		clientInformationHeaderValue: telemetry.ClientInformationHeaderValue(entryModulePath),
		logger:                       logger,
	}
	clone.CheckRedirect = sameOriginRedirects(client.CheckRedirect)
	return &clone
}

// sameOriginRedirects returns a redirect policy confined to the origin of the
// request a client was sent: its scheme and its host, port included, each
// compared exactly. The policy answers a redirect as follows:
//   - to another origin, it is not followed, and the client returns the
//     redirect response itself
//   - within the origin, checkRedirect decides
//   - within the origin when checkRedirect is nil, the client follows up to
//     maximumRedirects of them
//
// The confinement overrides checkRedirect because transport sets the apikey
// header and the global headers on every request it sends, each hop of a
// redirect included. The standard library strips only sensitive headers such
// as Authorization, and only from a hop to an unrelated host. A redirect
// followed to another origin would therefore hand that origin the project key,
// often the secret key, and a 307 or 308 would send it the request body too.
//
// Keeping those headers to the origin inside transport, and leaving redirects
// to checkRedirect alone, would still send that body to the other origin. It
// would also let the other origin's answer stand in for the project's own.
// Nor could such a redirect succeed against a Supabase service, since the hop
// would arrive without a key.
//
// Scheme and host are compared exactly, so a subdomain, a move from http to
// https, a host in another case and a default port written out each count as
// another origin. The comparison errs toward refusing a redirect that would
// have been safe to follow.
//
// A refused redirect ends in [http.ErrUseLastResponse] rather than an error of
// its own, so the client returns the redirect response. Each domain module
// then reports it as it reports any other status outside 2xx. An error would
// instead come back as a *url.Error whose text holds the redirect's Location.
func sameOriginRedirects(checkRedirect func(*http.Request, []*http.Request) error) func(*http.Request, []*http.Request) error {
	return func(request *http.Request, via []*http.Request) error {
		origin := via[0].URL
		if request.URL.Scheme != origin.Scheme || request.URL.Host != origin.Host {
			return http.ErrUseLastResponse
		}
		if checkRedirect != nil {
			return checkRedirect(request, via)
		}
		if len(via) >= maximumRedirects {
			return fmt.Errorf("stopped after %d redirects", maximumRedirects)
		}
		return nil
	}
}

// RoundTrip implements [http.RoundTripper].
// It injects the project API key header and any global headers, then
// delegates to the wrapped transport. Precedence: existing request headers win
// over global defaults, the apikey header is always the project key and
// X-Client-Info is the SDK's own value only when neither the request nor the
// global headers carry one, matched as [http.Header] matches, without regard
// to case. The transport never sets Authorization: that header carries an
// end-user's JWT, supplied by the application when acting for a signed-in
// user. Each round trip writes one debug log emission through the configured
// logger. A redirect response whose Location header does not parse as a URL
// is returned without that header.
func (tr *transport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())

	for key, values := range tr.headers {
		if clone.Header.Get(key) != "" {
			continue
		}
		for _, value := range values {
			clone.Header.Add(key, value)
		}
	}

	clone.Header.Set("apikey", tr.apiKey)
	if clone.Header.Get("X-Client-Info") == "" {
		clone.Header.Set("X-Client-Info", tr.clientInformationHeaderValue)
	}

	start := time.Now()
	response, err := tr.base.RoundTrip(clone)
	tr.logRoundTrip(clone, response, err, time.Since(start))

	if response != nil {
		// Without this, the client would quote a Location it cannot parse, and any
		// secret the header carries, in the error it fails the request with.
		removeUnparsableLocation(response)
	}

	return response, err
}

// removeUnparsableLocation removes the Location header from response when
// response has a 3xx status and the header does not parse as a URL.
//
// A redirect's Location can carry a secret, such as the access token in the
// redirect that ends a sign-in. [http.Client] parses the header before its
// redirect policy runs, and where the header ends up depends on the outcome:
//   - a Location that parses is followed, or returned in the response, as the
//     redirect policy decides
//   - a Location that parses but that the redirect policy fails on goes into
//     the URL of the error, a field that can be rewritten
//   - a Location that does not parse is quoted whole in the cause of the error
//     the request fails with
//   - a redirect without a Location is returned as the response itself
//
// So a Location that does not parse is the only one that reaches the cause of
// an error, which makes it the cue. Removing it turns that failure into the
// last case above. The cause could not be cleaned afterwards instead. It has
// no type of its own and wraps nothing, so only its wording identifies it. Go
// does not promise to keep that wording.
//
// The check is [url.Parse], the parser [http.Client] reads a Location with, so
// the two agree on which headers do not parse. Such a header is no use as a
// URL, so removing it loses nothing a caller could follow. Any 3xx status
// counts, not only those [http.Client] follows, so the removal holds whichever
// statuses a later Go follows.
func removeUnparsableLocation(response *http.Response) {
	if response.StatusCode < 300 || response.StatusCode >= 400 {
		return
	}
	if _, err := url.Parse(response.Header.Get("Location")); err != nil {
		response.Header.Del("Location")
	}
}

// logRoundTrip writes one debug log emission for the round trip, carrying the
// request method, host, path, outcome and duration. The outcome is the
// response's status or, for a round trip that failed, one word for the kind of
// failure. Bodies, query strings, header values and the text of err never
// appear in the emission. It writes nothing when the logger does not enable
// the debug level.
func (tr *transport) logRoundTrip(request *http.Request, response *http.Response, err error, duration time.Duration) {
	ctx := request.Context()
	if !tr.logger.Enabled(ctx, slog.LevelDebug) {
		return
	}
	attributes := []slog.Attr{
		slog.String("method", request.Method),
		slog.String("host", request.URL.Host),
		slog.String("path", request.URL.Path),
		slog.Duration("duration", duration),
	}
	if err != nil {
		tr.logger.LogAttrs(ctx, slog.LevelDebug, "supabase: request failed", append(attributes, slog.String("error", failureKind(ctx, err)))...)
		return
	}
	tr.logger.LogAttrs(ctx, slog.LevelDebug, "supabase: request completed", append(attributes, slog.Int("status", response.StatusCode))...)
}

// failureKind returns the word that stands for err in the log emission of a
// round trip that failed, where ctx is the context of its request:
//   - "timeout" when the deadline of ctx has passed, or when err reports
//     itself a timeout
//   - "canceled" when ctx is canceled
//   - "other" for any other failure
//
// The emission holds that word and never the text of err, which the transport
// did not write. That text can quote what a server sent, such as a status
// line or a header line that does not parse, and a transport the application
// supplied can put anything into it, the request's query string included. The
// caller still gets err itself, returned from the round trip.
//
// The word comes from ctx before err, because err alone does not always say.
// When the Timeout of an [http.Client] passes, the client cancels a request
// sent through this transport two ways at once. The request then fails with
// [context.DeadlineExceeded] or with an error that reports nothing, by
// whichever way wins. Either way, the deadline the client set on ctx has
// passed. A context canceled with a cause fails its request with that cause,
// not with [context.Canceled].
func failureKind(ctx context.Context, err error) string {
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= 0 {
		return "timeout"
	}
	if timeout, ok := errors.AsType[net.Error](err); ok && timeout.Timeout() {
		return "timeout"
	}
	if ctx.Err() != nil {
		return "canceled"
	}
	return "other"
}
