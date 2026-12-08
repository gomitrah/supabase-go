package postgrest_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/supabase/supabase-go/postgrest"
)

// cSpell:ignore ilike imatch phfts plfts wfts

// TestRPCRowsSendsPost pins the rows-shape wire form from both execution sides:
// through Execute a POST to rpc/<function> carries the arguments as one JSON
// object under the JSON media type with no Prefer header, and through Collect
// the same call additionally carries the execution-injected return=representation.
func TestRPCRowsSendsPost(t *testing.T) {
	t.Run("through Execute carries no Prefer", func(t *testing.T) {
		server, record := captureServer(t, http.StatusOK, "")

		_, err := postgrest.Execute(
			t.Context(),
			newTestClient(t, server),
			postgrest.RPC[map[string]any]("add_them").Arguments(map[string]any{"a": 1, "b": 2}).Rows(),
		)
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if got, want := record.request.Method, http.MethodPost; got != want {
			t.Errorf("method = %q, want %q", got, want)
		}
		if got, want := record.request.URL.Path, "/rest/v1/rpc/add_them"; got != want {
			t.Errorf("path = %q, want %q", got, want)
		}
		if got, want := string(record.body), `{"a":1,"b":2}`; got != want {
			t.Errorf("body = %s, want %s", got, want)
		}
		if got, want := record.request.Header.Get("Content-Type"), "application/json"; got != want {
			t.Errorf("Content-Type = %q, want %q", got, want)
		}
		if got := record.request.Header.Values("Prefer"); len(got) != 0 {
			t.Errorf("Prefer = %q, want none on an Execute", got)
		}
	})

	t.Run("through Collect carries return=representation", func(t *testing.T) {
		server, record := captureServer(t, http.StatusOK, "[]")

		_, _, err := postgrest.Collect(
			t.Context(),
			newTestClient(t, server),
			postgrest.RPC[map[string]any]("add_them").Arguments(map[string]any{"a": 1, "b": 2}).Rows(),
		)
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		if prefer := record.request.Header.Values("Prefer"); !slices.Contains(prefer, "return=representation") {
			t.Errorf("Prefer = %q, want it to carry return=representation", prefer)
		}
	})
}

// TestRPCRowsReadOnlySendsGet pins the read-only rows form: ReadOnly turns the
// call into a GET whose arguments travel in the query string - a string bare, a
// number verbatim, an array in the {1,2} literal form - with no body, no JSON
// media type and no Prefer header.
func TestRPCRowsReadOnlySendsGet(t *testing.T) {
	server, record := captureServer(t, http.StatusOK, "[]")

	_, _, err := postgrest.Collect(
		t.Context(),
		newTestClient(t, server),
		postgrest.
			RPC[map[string]any]("search_pieces").
			Arguments(map[string]any{"name": "cello", "count": 2, "ids": []int{1, 2}}).
			Rows().
			ReadOnly(),
	)
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if got, want := record.request.Method, http.MethodGet; got != want {
		t.Errorf("method = %q, want %q", got, want)
	}
	if got, want := record.request.URL.Path, "/rest/v1/rpc/search_pieces"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	query := record.request.URL.Query()
	if got, want := query.Get("name"), "cello"; got != want {
		t.Errorf("name = %q, want %q (a string travels bare)", got, want)
	}
	if got, want := query.Get("count"), "2"; got != want {
		t.Errorf("count = %q, want %q (a number travels verbatim)", got, want)
	}
	if got, want := query.Get("ids"), "{1,2}"; got != want {
		t.Errorf("ids = %q, want %q (an array travels as a literal)", got, want)
	}
	if len(record.body) != 0 {
		t.Errorf("body = %q, want empty (a GET sends no body)", record.body)
	}
	if got := record.request.Header.Get("Content-Type"); got != "" {
		t.Errorf("Content-Type = %q, want none (a GET sends no body)", got)
	}
	if got := record.request.Header.Values("Prefer"); len(got) != 0 {
		t.Errorf("Prefer = %q, want none on a GET read", got)
	}
}

// TestRPCReadOnlyArrayArgumentElements pins the Postgres array literal a
// read-only call sends in its query string for an array argument, one case per
// kind of element.
func TestRPCReadOnlyArrayArgumentElements(t *testing.T) {
	testCases := []struct {
		name   string
		values any
		want   string
	}{
		{"plain text", []string{"cello", "double bass"}, `{cello,double bass}`},
		{"a comma", []string{"a,b", "c"}, `{"a,b",c}`},
		{"braces", []string{"{x", "x}"}, `{"{x","x}"}`},
		{"a string shaped like a literal", []string{"{a,b}"}, `{"{a,b}"}`},
		{"a double quote", []string{`say "hi"`}, `{"say \"hi\""}`},
		{"a backslash", []string{`back\slash`}, `{"back\\slash"}`},
		{"whitespace at an edge", []string{" padded "}, `{" padded "}`},
		{"the empty string", []string{""}, `{""}`},
		{"NULL in any letter case", []string{"NULL", "null", "Null"}, `{"NULL","null","Null"}`},
		{"a null", []any{nil, "b"}, `{null,b}`},
		{"numbers and booleans", []any{-2.5, 1e21, true}, `{-2.5,1e+21,true}`},
		{"an object", []map[string]int{{"a": 1}}, `{"{\"a\":1}"}`},
		{"a nested array", [][]string{{"a,b"}, {"c"}}, `{{"a,b"},{c}}`},
		{"an empty array", []string{}, `{}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			server, record := captureServer(t, http.StatusOK, "[]")

			_, _, err := postgrest.Collect(
				t.Context(),
				newTestClient(t, server),
				postgrest.RPC[map[string]any]("f").Arguments(map[string]any{"values": testCase.values}).Rows().ReadOnly(),
			)
			if err != nil {
				t.Fatalf("Collect: %v", err)
			}
			if got := record.request.URL.Query().Get("values"); got != testCase.want {
				t.Errorf("values = %s, want %s", got, testCase.want)
			}
		})
	}
}

// TestRPCReadOnlyRequestByArgument pins the request a read-only call sends for
// each kind of argument: its method, its query string and its body. The call
// is a GET whatever its arguments hold, so every argument travels in the query
// string, those that cannot reach the function from there included.
func TestRPCReadOnlyRequestByArgument(t *testing.T) {
	type requestCase struct {
		name      string
		arguments map[string]any
		method    string
		query     string
		body      string
	}
	testCases := []requestCase{
		{"a string", map[string]any{"name": "cello"}, http.MethodGet, "name=cello", ""},
		{"the empty string", map[string]any{"name": ""}, http.MethodGet, "name=", ""},
		{"a whole number", map[string]any{"count": 2}, http.MethodGet, "count=2", ""},
		{"a fraction", map[string]any{"ratio": 1.5}, http.MethodGet, "ratio=1.5", ""},
		{"a boolean", map[string]any{"flag": true}, http.MethodGet, "flag=true", ""},
		{"two arguments", map[string]any{"b": 2, "a": 1}, http.MethodGet, "a=1&b=2", ""},
		{"a name that starts with an option's name", map[string]any{"order_by": "title"}, http.MethodGet, "order_by=title", ""},
		{"a dot with no operator before it", map[string]any{"name": "nothing.new"}, http.MethodGet, "name=nothing.new", ""},
		{"an operator with letters before its dot", map[string]any{"name": "equal.to"}, http.MethodGet, "name=equal.to", ""},
		{"an operator in capitals", map[string]any{"name": "EQ.5"}, http.MethodGet, "name=EQ.5", ""},
		{"an operator after the start", map[string]any{"name": "a.eq.5"}, http.MethodGet, "name=a.eq.5", ""},
		{"a modifier left open", map[string]any{"name": "wfts(english"}, http.MethodGet, "name=wfts(english", ""},
		{"a modifier with no dot after it", map[string]any{"name": "fts(x)y"}, http.MethodGet, "name=fts(x)y", ""},
		{"a null", map[string]any{"name": nil}, http.MethodGet, "name=null", ""},
		{"an array", map[string]any{"ids": []int{1, 2}}, http.MethodGet, "ids=%7B1,2%7D", ""},
		{"an empty array", map[string]any{"ids": []int{}}, http.MethodGet, "ids=%7B%7D", ""},
		{"an object", map[string]any{"options": map[string]int{"depth": 1}}, http.MethodGet, "options=%7B%22depth%22:1%7D", ""},
		{"a dot in a name", map[string]any{"piece.title": "x"}, http.MethodGet, "piece.title=x", ""},
		{"a string starting not.", map[string]any{"name": "not.available"}, http.MethodGet, "name=not.available", ""},
		{"an operator, a modifier and a dot", map[string]any{"name": "fts(english).cat"}, http.MethodGet, "name=fts(english).cat", ""},
		{"a null beside a number", map[string]any{"count": 2, "name": nil}, http.MethodGet, "count=2&name=null", ""},
	}
	for _, option := range []string{"select", "columns", "on_conflict", "order", "limit", "offset", "and", "or"} {
		testCases = append(testCases, requestCase{"an argument named " + option, map[string]any{option: "x"}, http.MethodGet, option + "=x", ""})
	}
	for _, operator := range []string{
		"eq", "neq", "gt", "gte", "lt", "lte", "like", "ilike", "match", "imatch",
		"cs", "cd", "ov", "sl", "sr", "nxl", "nxr", "adj", "in", "is", "isdistinct",
		"fts", "plfts", "phfts", "wfts",
	} {
		testCases = append(testCases, requestCase{"a string starting " + operator + ".", map[string]any{"name": operator + ".x"}, http.MethodGet, "name=" + operator + ".x", ""})
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			server, record := captureServer(t, http.StatusOK, "[]")

			_, _, err := postgrest.Collect(
				t.Context(),
				newTestClient(t, server),
				postgrest.RPC[map[string]any]("f").Arguments(testCase.arguments).Rows().ReadOnly(),
			)
			if err != nil {
				t.Fatalf("Collect: %v", err)
			}
			if got := record.request.Method; got != testCase.method {
				t.Errorf("method = %q, want %q", got, testCase.method)
			}
			if got := record.request.URL.RawQuery; got != testCase.query {
				t.Errorf("query = %q, want %q", got, testCase.query)
			}
			if got := string(record.body); got != testCase.body {
				t.Errorf("body = %s, want %s", got, testCase.body)
			}
		})
	}
}

// TestRPCReadOnlyNullArgumentHeaders pins the headers of a read-only call that
// holds a null argument, sent through Collect by a client with a schema set.
// The call is a GET, so it names the schema on Accept-Profile and carries
// neither a JSON media type nor a Prefer header.
func TestRPCReadOnlyNullArgumentHeaders(t *testing.T) {
	server, record := captureServer(t, http.StatusOK, "[]")

	_, _, err := postgrest.Collect(
		t.Context(),
		newTestClient(t, server).WithSchema("personal"),
		postgrest.RPC[map[string]any]("f").Arguments(map[string]any{"name": nil}).Rows().ReadOnly(),
	)
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if got, want := record.request.Header.Get("Accept-Profile"), "personal"; got != want {
		t.Errorf("Accept-Profile = %q, want %q", got, want)
	}
	if got := record.request.Header.Get("Content-Profile"); got != "" {
		t.Errorf("Content-Profile = %q, want none", got)
	}
	if got := record.request.Header.Get("Content-Type"); got != "" {
		t.Errorf("Content-Type = %q, want none", got)
	}
	if got := record.request.Header.Values("Prefer"); len(got) != 0 {
		t.Errorf("Prefer = %q, want none", got)
	}
}

// TestRPCValueDecodesWholeBody pins the value shape through CollectRaw in both
// transports: a synthesized bare 3 decodes whole into an int, with no row-array
// unwrapping, whether the call is a POST or its read-only GET.
func TestRPCValueDecodesWholeBody(t *testing.T) {
	testCases := []struct {
		name string
		call postgrest.RawQuery[int]
	}{
		{
			name: "Value POST",
			call: postgrest.RPC[int]("add_them").Arguments(map[string]any{"a": 1, "b": 2}).Value(),
		},
		{
			name: "Value ReadOnly GET",
			call: postgrest.RPC[int]("add_them").Arguments(map[string]any{"a": 1, "b": 2}).Value().ReadOnly(),
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			server, _ := captureServer(t, http.StatusOK, "3")

			value, response, err := postgrest.CollectRaw(t.Context(), newTestClient(t, server), testCase.call)
			if err != nil {
				t.Fatalf("CollectRaw: %v", err)
			}
			if value != 3 {
				t.Errorf("value = %d, want 3", value)
			}
			if response.HTTPStatus != http.StatusOK {
				t.Errorf("HTTPStatus = %d, want 200", response.HTTPStatus)
			}
		})
	}
}

// TestCollectRawDecodesTableQueryWholeArray pins that CollectRaw is not scoped
// to functions: a table read's array body decodes wholesale into a slice
// through an ordinary From builder, whose type parameter names the whole-body
// target the array decodes into.
func TestCollectRawDecodesTableQueryWholeArray(t *testing.T) {
	server, _ := captureServer(t, http.StatusOK, `[{"id":1,"name":"violin"},{"id":2,"name":"flute"}]`)

	rows, _, err := postgrest.CollectRaw(
		t.Context(),
		newTestClient(t, server),
		postgrest.From[[]instrument]("instruments"),
	)
	if err != nil {
		t.Fatalf("CollectRaw: %v", err)
	}
	want := []instrument{{ID: 1, Name: "violin"}, {ID: 2, Name: "flute"}}
	if !slices.Equal(rows, want) {
		t.Errorf("rows = %+v, want %+v", rows, want)
	}
}

// TestRPCVoidExecutes pins the void call: Execute sends a POST to rpc/<function>
// carrying the empty-object body, decodes nothing and reports the response
// metadata, with no Prefer header.
func TestRPCVoidExecutes(t *testing.T) {
	server, record := captureServer(t, http.StatusNoContent, "")

	response, err := postgrest.Execute(
		t.Context(),
		newTestClient(t, server),
		postgrest.RPCVoid("refresh_reporting_view"),
	)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if response.HTTPStatus != http.StatusNoContent {
		t.Errorf("HTTPStatus = %d, want 204", response.HTTPStatus)
	}
	if got, want := record.request.Method, http.MethodPost; got != want {
		t.Errorf("method = %q, want %q", got, want)
	}
	if got, want := record.request.URL.Path, "/rest/v1/rpc/refresh_reporting_view"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	if got, want := string(record.body), "{}"; got != want {
		t.Errorf("body = %q, want %q (no arguments sends an empty object)", got, want)
	}
	if got := record.request.Header.Values("Prefer"); len(got) != 0 {
		t.Errorf("Prefer = %q, want none on an Execute", got)
	}
}

// TestRPCNoArguments pins the never-filler contract: omitting Arguments sends
// the empty object under the POST forms and a bare query under ReadOnly, so the
// function runs on its parameter defaults either way.
func TestRPCNoArguments(t *testing.T) {
	t.Run("POST form sends an empty object", func(t *testing.T) {
		server, record := captureServer(t, http.StatusOK, "[]")

		_, _, err := postgrest.Collect(
			t.Context(),
			newTestClient(t, server),
			postgrest.RPC[map[string]any]("current_repertoire").Rows(),
		)
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		if got, want := string(record.body), "{}"; got != want {
			t.Errorf("body = %q, want %q", got, want)
		}
	})

	t.Run("ReadOnly form sends a bare query", func(t *testing.T) {
		server, record := captureServer(t, http.StatusOK, "[]")

		_, _, err := postgrest.Collect(
			t.Context(),
			newTestClient(t, server),
			postgrest.RPC[map[string]any]("current_repertoire").Rows().ReadOnly(),
		)
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		if got := record.request.URL.RawQuery; got != "" {
			t.Errorf("query = %q, want empty (no arguments sends a bare query)", got)
		}
		if len(record.body) != 0 {
			t.Errorf("body = %q, want empty", record.body)
		}
	})
}

// TestRPCArgumentsReplace pins replace-on-write on both entries: a later
// Arguments supersedes an earlier one, so only the final object travels.
func TestRPCArgumentsReplace(t *testing.T) {
	t.Run("on the generic entry", func(t *testing.T) {
		server, record := captureServer(t, http.StatusOK, "[]")

		_, _, err := postgrest.Collect(
			t.Context(),
			newTestClient(t, server),
			postgrest.
				RPC[map[string]any]("f").
				Arguments(map[string]any{"a": 1}).
				Arguments(map[string]any{"b": 2}).
				Rows(),
		)
		if err != nil {
			t.Fatalf("Collect: %v", err)
		}
		if got, want := string(record.body), `{"b":2}`; got != want {
			t.Errorf("body = %s, want %s (a later Arguments replaces an earlier one)", got, want)
		}
	})

	t.Run("on the void entry", func(t *testing.T) {
		server, record := captureServer(t, http.StatusNoContent, "")

		_, err := postgrest.Execute(
			t.Context(),
			newTestClient(t, server),
			postgrest.
				RPCVoid("f").
				Arguments(map[string]any{"a": 1}).
				Arguments(map[string]any{"b": 2}),
		)
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if got, want := string(record.body), `{"b":2}`; got != want {
			t.Errorf("body = %s, want %s (a later Arguments replaces an earlier one)", got, want)
		}
	})
}

// TestRPCReadOnlyArgumentsMustBeObject pins the read-only argument contract: an
// array (or any non-object) cannot become named query parameters, so the call
// parks a deferred error that surfaces at the executing function with no I/O.
func TestRPCReadOnlyArgumentsMustBeObject(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		t.Error("no HTTP request should be made when read-only arguments are not an object")
	}))
	defer server.Close()

	_, _, err := postgrest.Collect(
		t.Context(),
		newTestClient(t, server),
		postgrest.RPC[map[string]any]("f").Arguments([]int{1, 2, 3}).Rows().ReadOnly(),
	)
	if err == nil {
		t.Fatal("Collect succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "must be a JSON object") {
		t.Errorf("err = %v, want it to mention the JSON object requirement", err)
	}
}

// TestRPCFunctionNameIsEscaped pins that a function name travels as one escaped
// path segment, so a name carrying URL structure names the function literally
// rather than steering the request.
func TestRPCFunctionNameIsEscaped(t *testing.T) {
	server, record := captureServer(t, http.StatusNoContent, "")

	_, err := postgrest.Execute(
		t.Context(),
		newTestClient(t, server),
		postgrest.RPCVoid("a/b"),
	)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got, want := record.request.URL.EscapedPath(), "/rest/v1/rpc/a%2Fb"; got != want {
		t.Errorf("escaped path = %q, want %q (a function name is one escaped segment)", got, want)
	}
}

// TestRPCEmptyFunctionName pins that an empty function name fails with
// ErrMissingFunction before any I/O, distinct from the empty-table sentinel,
// through each executing function that reaches an RPC call.
func TestRPCEmptyFunctionName(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		t.Error("no HTTP request should be made for an empty function name")
	}))
	defer server.Close()

	t.Run("void call through Execute", func(t *testing.T) {
		_, err := postgrest.Execute(t.Context(), newTestClient(t, server), postgrest.RPCVoid(""))
		if !errors.Is(err, postgrest.ErrMissingFunction) {
			t.Errorf("want ErrMissingFunction, got %v", err)
		}
	})

	t.Run("rows call through Collect", func(t *testing.T) {
		_, _, err := postgrest.Collect(t.Context(), newTestClient(t, server), postgrest.RPC[map[string]any]("").Rows())
		if !errors.Is(err, postgrest.ErrMissingFunction) {
			t.Errorf("want ErrMissingFunction, got %v", err)
		}
	})

	t.Run("value call through CollectRaw", func(t *testing.T) {
		_, _, err := postgrest.CollectRaw(t.Context(), newTestClient(t, server), postgrest.RPC[int]("").Value())
		if !errors.Is(err, postgrest.ErrMissingFunction) {
			t.Errorf("want ErrMissingFunction, got %v", err)
		}
	})
}
