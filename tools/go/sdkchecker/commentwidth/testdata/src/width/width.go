// Package width holds comment lines under, at and over the limit of 100 columns.
package width

// This line is 100 columns wide, which is as wide as a comment line may be, so the check passes it.

// want +1 `comment line is 101 columns wide, where a tab counts as 4 and the limit is 100`
// This line is 101 columns wide, one column more than a comment line may be here, so it is reported.

// A character of several bytes, such as →, counts as one column, and this line of 100 columns fits.

// A code block line is never reported:
//
//	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.JoinPath("users", id).String(), nil)

// A line whose last word is a URL is never reported while the URL starts within the limit:
//
// [link definition]: https://example.com/a/path/that/carries/this/line/past/the/limit/of/one/hundred/columns
// https://example.com/a/second/path/that/carries/this/line/well/past/the/limit/of/one/hundred/columns/too
// The specification is at https://example.com/a/third/path/that/carries/this/line/past/the/limit/as/well
// A URL whose first character sits in column 100 keeps its line from a report however long it is: https://example.com/a/path

// want +1 `comment line is 126 columns wide`
// A URL whose first character sits in column 101 leaves its line to a report, however short it is: https://example.com/a/path

// want +1 `comment line is 109 columns wide`
// A URL before the last word, as in https://example.com/a/path/of/some/length here, leaves the line to wrap.

// Trailing is declared on a line that its trailing comment carries past the limit.
const Trailing = 1 // a comment that follows code on its line is never reported, however wide that makes the line

// Indented holds comment lines that sit one tab in.
func Indented() {
	// A tab counts as four columns, so this line of 96 characters after the tab reaches column 100.

	// want +1 `comment line is 101 columns wide`
	// A tab counts as four columns, and this line of 97 characters after the tab reaches column 101.
}
