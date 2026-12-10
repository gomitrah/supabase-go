// Package commentwidth defines an analyzer for comment lines wider than the
// limit this repository sets.
package commentwidth

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/token"
	"strings"
	"unicode/utf8"

	"golang.org/x/tools/go/analysis"
)

const (
	// limit is the greatest width a comment line may have, in columns.
	limit = 100

	// tabWidth is the number of columns a tab counts as.
	tabWidth = 4
)

// Analyzer reports each line that holds only a // comment and is wider than
// limit columns, where a tab counts as tabWidth columns and any other
// character as one. Test files are checked.
//
// Two kinds of line are never reported:
//   - a code block line, where a tab follows the //
//   - a line whose last word is a URL that starts within the limit
//
// A comment that follows code on its line is not checked, and neither is a
// /* */ comment.
var Analyzer = &analysis.Analyzer{
	Name: "commentwidth",
	Doc:  fmt.Sprintf("report comment lines wider than %d columns", limit),
	Run:  run,
}

// run checks every comment in the files of pass's package.
func run(pass *analysis.Pass) (any, error) {
	for _, file := range pass.Files {
		tokenFile := pass.Fset.File(file.Pos())
		source, err := pass.ReadFile(tokenFile.Name())
		if err != nil {
			return nil, err
		}
		for _, group := range file.Comments {
			for _, comment := range group.List {
				checkComment(pass, tokenFile, source, comment)
			}
		}
	}
	return nil, nil
}

// checkComment reports comment when it is a // comment alone on a line wider
// than the limit, unless that line is a code block line or ends in a URL.
// source is the content of tokenFile, the file that holds comment.
func checkComment(pass *analysis.Pass, tokenFile *token.File, source []byte, comment *ast.Comment) {
	offset := tokenFile.Offset(comment.Slash)
	lineStart := bytes.LastIndexByte(source[:offset], '\n') + 1
	preceding := string(source[lineStart:offset])
	if !strings.HasPrefix(comment.Text, "//") || strings.TrimSpace(preceding) != "" {
		return
	}
	line := preceding + comment.Text
	width := columns(line)
	if width <= limit || strings.HasPrefix(comment.Text, "//\t") || endsInURL(line) {
		return
	}
	pass.Reportf(comment.Slash, "comment line is %d columns wide, where a tab counts as %d and the limit is %d", width, tabWidth, limit)
}

// columns returns the width of text, where a tab counts as tabWidth columns
// and any other character as one.
func columns(text string) int {
	return utf8.RuneCountInString(text) + (tabWidth-1)*strings.Count(text, "\t")
}

// endsInURL reports whether the last word of line is a URL that starts within
// the limit. Any word that holds :// is a URL.
func endsInURL(line string) bool {
	wordStart := strings.LastIndexAny(line, " \t") + 1
	return strings.Contains(line[wordStart:], "://") && columns(line[:wordStart]) < limit
}
