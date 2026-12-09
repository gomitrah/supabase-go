package postgrest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/supabase/supabase-go/postgrest/internal/request"
)

// cSpell:ignore ilike imatch phfts plfts wfts

// rpcPathSegment is the fixed first path segment PostgREST mounts its function
// endpoint under, so a call addresses rpc/<function>.
const rpcPathSegment = "rpc"

// isFunctionCall reports whether path addresses a function: two segments, the
// first of which is rpcPathSegment. A path of one segment addresses a
// relation, even one named rpc.
func isFunctionCall(path []string) bool {
	return len(path) == 2 && path[0] == rpcPathSegment
}

// RPC begins a call of the named Postgres function whose result decodes into T.
// The call cannot execute until a result shape is chosen: [RPCBuilder.Rows] for
// a function returning a set of rows, decoded one element into T by [Collect]
// and its kin, or [RPCBuilder.Value] for a function returning one JSON value,
// decoded whole into T by [CollectRaw]. Chain [RPCBuilder.Arguments] first to
// pass inputs. For a function returning nothing, use [RPCVoid] instead.
//
// The returned builder is a pure immutable value carrying no client, exactly
// like [From]'s, so a call may be declared once and executed later.
func RPC[T any](function string) RPCBuilder[T] {
	return RPCBuilder[T]{function: function}
}

// RPCVoid begins a call of a Postgres function that returns nothing, ready for
// [Execute] with no result shape to declare. Chain [RPCVoidCall.Arguments] to
// pass inputs. For a function that returns rows or a value, use [RPC] instead.
func RPCVoid(function string) RPCVoidCall {
	return RPCVoidCall{function: function}
}

// RPCBuilder is a function call still awaiting its result shape. [RPCBuilder.Rows]
// and [RPCBuilder.Value] declare the shape and yield an executable call.
// [RPCBuilder.Arguments] passes the inputs. The builder itself cannot execute,
// since the shape governs how the result decodes.
// An RPCBuilder is an immutable value.
type RPCBuilder[T any] struct {
	function  string
	arguments any
}

// Arguments passes inputs to the function. The value marshals with
// [encoding/json], so a map[string]any or a tagged struct produces the named
// parameters PostgREST reads, while an array or bare value produces the
// single-unnamed-parameter call. PostgREST accepts an array body only when
// every element is an object carrying one shared key set, rejecting others
// with code PGRST102. Omitting Arguments runs the function on its parameter
// defaults. A later Arguments replaces an earlier one. The call holds the
// value unread until it executes, so what is sent reflects the value as it
// stands at execution.
func (r RPCBuilder[T]) Arguments(arguments any) RPCBuilder[T] {
	r.arguments = arguments
	return r
}

// Rows declares that the function returns a set of rows, decoded one element
// into T by [Collect] and its kin exactly as a table read is. The call is sent
// as a POST, which runs every function, so chain [RPCRowsCall.ReadOnly] when
// the function only reads. Passing the returned call to [Execute] runs the
// function and discards its rows.
func (r RPCBuilder[T]) Rows() RPCRowsCall[T] {
	return RPCRowsCall[T](r)
}

// Value declares that the function returns one JSON value - a scalar such as 3
// or "ONLINE", an object or an array - decoded whole into T by [CollectRaw].
// The call is sent as a POST, which runs every function, so chain
// [RPCValueCall.ReadOnly] when the function only reads.
func (r RPCBuilder[T]) Value() RPCValueCall[T] {
	return RPCValueCall[T](r)
}

// RPCRowsCall is a function call declared to return rows, sent as a POST so it
// runs every function. Pass it to [Collect] and its kin to decode the rows, to
// [CollectRaw] to decode the whole result array, or to [Execute] to run it and
// discard the rows. Chain [RPCRowsCall.ReadOnly] to declare the function
// read-only and send it as a GET when its arguments can travel in the query
// string.
// An RPCRowsCall is an immutable value.
type RPCRowsCall[T any] struct {
	function  string
	arguments any
}

// ReadOnly declares that the function only reads, so the call is sent as a GET
// whose arguments travel in the query string.
//
// PostgREST runs a GET in a READ ONLY transaction, where a function that
// writes fails. A GET is also eligible for automatic retries, HTTP caching and
// Supabase read replicas.
//
// The call is sent as a POST instead, as it is without ReadOnly, when one of
// its arguments cannot reach the function as a query parameter:
//   - the argument's name is one PostgREST reads as an option of the request:
//     select, columns, on_conflict, order, limit, offset, and, or
//   - the argument's name contains a dot
//   - the argument is null, an array or an object
//   - the argument is a string that starts with not. or with a filter
//     [operator], an optional parenthesized modifier and a dot, such as eq.5,
//     in.the.park or fts(english).cat
//
// A call sent as a POST is never retried. PostgREST runs it in a READ ONLY
// transaction only when the function is declared STABLE or IMMUTABLE, so
// ReadOnly does not stop a VOLATILE function from writing.
//
// The returned call cannot run through [Execute].
//
// [operator]: https://docs.postgrest.org/en/stable/references/api/tables_views.html#operators
func (c RPCRowsCall[T]) ReadOnly() RPCReadOnlyRowsCall[T] {
	return RPCReadOnlyRowsCall[T](c)
}

func (c RPCRowsCall[T]) postState() queryState[T] {
	return queryState[T]{request: rpcPostRequest(c.function, c.arguments)}
}

// state implements [Query].
func (c RPCRowsCall[T]) state() queryState[T] { return c.postState() }

// rawState implements [RawQuery].
func (c RPCRowsCall[T]) rawState() queryState[T] { return c.postState() }

// executeState implements [Mutation].
func (c RPCRowsCall[T]) executeState() queryState[T] { return c.postState() }

// mutation implements [Mutation].
func (RPCRowsCall[T]) mutation() {}

// RPCReadOnlyRowsCall is a rows-returning function call declared read-only,
// sent as [RPCRowsCall.ReadOnly] documents: as a GET, which qualifies for
// automatic retries, or as a POST when an argument cannot travel in the query
// string. Pass it to [Collect] and its kin to decode the rows, or to
// [CollectRaw] to decode the whole result array.
// An RPCReadOnlyRowsCall is an immutable value.
type RPCReadOnlyRowsCall[T any] struct {
	function  string
	arguments any
}

func (c RPCReadOnlyRowsCall[T]) readOnlyState() queryState[T] {
	return queryState[T]{request: rpcReadOnlyRequest(c.function, c.arguments)}
}

// state implements [Query].
func (c RPCReadOnlyRowsCall[T]) state() queryState[T] { return c.readOnlyState() }

// rawState implements [RawQuery].
func (c RPCReadOnlyRowsCall[T]) rawState() queryState[T] { return c.readOnlyState() }

// RPCValueCall is a function call declared to return one JSON value, sent as a
// POST so it runs every function. Pass it to [CollectRaw] to decode the whole
// body into T. Chain [RPCValueCall.ReadOnly] to declare the function read-only
// and send it as a GET when its arguments can travel in the query string.
// An RPCValueCall is an immutable value.
type RPCValueCall[T any] struct {
	function  string
	arguments any
}

// ReadOnly declares that the function only reads, sending the call as
// [RPCRowsCall.ReadOnly] documents: as a GET whose arguments travel in the
// query string, or as a POST when one of them cannot travel there.
func (c RPCValueCall[T]) ReadOnly() RPCReadOnlyValueCall[T] {
	return RPCReadOnlyValueCall[T](c)
}

// rawState implements [RawQuery].
func (c RPCValueCall[T]) rawState() queryState[T] {
	return queryState[T]{request: rpcPostRequest(c.function, c.arguments)}
}

// RPCReadOnlyValueCall is a value-returning function call declared read-only,
// sent as [RPCRowsCall.ReadOnly] documents: as a GET, which qualifies for
// automatic retries, or as a POST when an argument cannot travel in the query
// string. Pass it to [CollectRaw] to decode the whole body into T.
// An RPCReadOnlyValueCall is an immutable value.
type RPCReadOnlyValueCall[T any] struct {
	function  string
	arguments any
}

// rawState implements [RawQuery].
func (c RPCReadOnlyValueCall[T]) rawState() queryState[T] {
	return queryState[T]{request: rpcReadOnlyRequest(c.function, c.arguments)}
}

// RPCVoidCall is a call of a function that returns nothing, ready for [Execute],
// which runs it and decodes no body. It carries no result shape and no
// read-only form: a call that returns nothing has only "run it".
// An RPCVoidCall is an immutable value.
type RPCVoidCall struct {
	function  string
	arguments any
}

// Arguments passes inputs to the function, exactly as [RPCBuilder.Arguments]
// does. Omitting Arguments runs the function on its parameter defaults, and a
// later Arguments replaces an earlier one.
func (c RPCVoidCall) Arguments(arguments any) RPCVoidCall {
	c.arguments = arguments
	return c
}

// executeState implements [Mutation]. RPCVoidCall carries no result type, so it
// satisfies Mutation[struct{}], and [Execute] infers that type parameter with
// no ceremony at the call site.
func (c RPCVoidCall) executeState() queryState[struct{}] {
	return queryState[struct{}]{request: rpcPostRequest(c.function, c.arguments)}
}

// mutation implements [Mutation].
func (RPCVoidCall) mutation() {}

// rpcPostRequest builds the POST form of a function call: the arguments as the
// JSON request body, or the empty object when none were given so the function
// runs on its parameter defaults. A marshaling failure is parked as a deferred
// build error, surfacing at the executing function rather than on the wire.
func rpcPostRequest(function string, arguments any) request.Request {
	post := request.New(http.MethodPost, rpcPathSegment, function)
	if arguments == nil {
		return post.WithBody([]byte("{}"))
	}
	body, err := json.Marshal(arguments)
	if err != nil {
		return post.WithError(fmt.Errorf("postgrest: encoding rpc arguments: %w", err))
	}
	return post.WithBody(body)
}

// rpcReadOnlyRequest builds the request of a function call declared read-only.
// It is a GET carrying each key of the arguments object as a query parameter,
// or a bare GET when no arguments were given. When rpcQueryParameter reports
// that an argument cannot travel that way, it is the POST that rpcPostRequest
// builds, its body the arguments as already encoded. Arguments that do not
// marshal to a JSON object park a deferred build error, since only an object
// maps onto named query parameters.
func rpcReadOnlyRequest(function string, arguments any) request.Request {
	get := request.New(http.MethodGet, rpcPathSegment, function)
	if arguments == nil {
		return get
	}
	encoded, object, err := rpcArgumentsObject(arguments)
	if err != nil {
		return get.WithError(err)
	}
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		value, travels := rpcQueryParameter(key, object[key])
		if !travels {
			return rpcPostRequest(function, json.RawMessage(encoded))
		}
		get = get.WithParameter(key, value)
	}
	return get
}

// rpcArgumentsObject encodes arguments as JSON and reads the encoding back as
// an object, so its keys can travel as query parameters. It returns the
// encoding beside the object. A value that does not encode to an object - an
// array or a scalar - yields an error naming the read-only requirement.
func rpcArgumentsObject(arguments any) ([]byte, map[string]json.RawMessage, error) {
	encoded, err := json.Marshal(arguments)
	if err != nil {
		return nil, nil, fmt.Errorf("postgrest: encoding rpc arguments: %w", err)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &object); err != nil {
		return nil, nil, fmt.Errorf("postgrest: read-only rpc arguments must be a JSON object: %w", err)
	}
	return encoded, object, nil
}

// rpcRequestOptions holds the query parameter names PostgREST reads as options
// of a request, never as arguments of the function it calls.
var rpcRequestOptions = []string{"select", "columns", "on_conflict", "order", "limit", "offset", "and", "or"}

// filterOperators holds the operators that open a PostgREST filter, as eq
// opens eq.5.
var filterOperators = []string{
	"eq", "neq", "gt", "gte", "lt", "lte", "like", "ilike", "match", "imatch",
	"cs", "cd", "ov", "sl", "sr", "nxl", "nxr", "adj", "in", "is", "isdistinct",
	"fts", "plfts", "phfts", "wfts",
}

// rpcQueryParameter renders the argument called name as the value of its
// query parameter: a JSON string bare and a number or boolean as its JSON
// text. It reports false when the argument cannot reach the function as a
// query parameter:
//   - name is one of rpcRequestOptions
//   - name contains a dot, which PostgREST reads as the path of an embedded
//     resource
//   - the value is null, an array or an object
//   - the value's text starts like a filter, as startsLikeFilter reports
func rpcQueryParameter(name string, raw json.RawMessage) (string, bool) {
	if slices.Contains(rpcRequestOptions, name) || strings.Contains(name, ".") {
		return "", false
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", true
	}
	text := string(trimmed)
	switch trimmed[0] {
	case 'n', '[', '{':
		return "", false
	case '"':
		var unquoted string
		if err := json.Unmarshal(trimmed, &unquoted); err == nil {
			text = unquoted
		}
	}
	return text, !startsLikeFilter(text)
}

// startsLikeFilter reports whether text starts the way a PostgREST filter
// does: with not and a dot, or with one of filterOperators, an optional
// parenthesized modifier and a dot, as eq.5, like(any).{a*,b*} and
// fts(english).cat do.
func startsLikeFilter(text string) bool {
	if strings.HasPrefix(text, "not.") {
		return true
	}
	for _, operator := range filterOperators {
		rest, found := strings.CutPrefix(text, operator)
		if !found {
			continue
		}
		if strings.HasPrefix(rest, "(") {
			if _, afterModifier, closed := strings.Cut(rest, ")"); closed {
				rest = afterModifier
			}
		}
		if strings.HasPrefix(rest, ".") {
			return true
		}
	}
	return false
}

// Compile-time proof that each RPC call type satisfies exactly the sealed
// interfaces its result shape and transport allow. A drift that
// added a forbidden capability - a Value call decoding rows, a read-only call
// reaching [Execute], a void call reaching [Collect] - would fail to compile a
// line below rather than at a distant call site.
var (
	_ Query[any]         = RPCRowsCall[any]{}
	_ Mutation[any]      = RPCRowsCall[any]{}
	_ Query[any]         = RPCReadOnlyRowsCall[any]{}
	_ RawQuery[any]      = RPCValueCall[any]{}
	_ RawQuery[any]      = RPCReadOnlyValueCall[any]{}
	_ Mutation[struct{}] = RPCVoidCall{}
)
