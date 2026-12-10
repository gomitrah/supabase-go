// Command sdkchecker analyzes the Go packages its arguments name with this
// repository's own analyzers, reporting each finding on standard error. It
// exits non-zero when it reports a finding or cannot analyze a package.
//
// The repository entry point is ./scripts/lint.sh, which runs it in two ways.
// One applies every analyzer but commentwidth to the non-test files of each
// published module:
//
//	sdkchecker -test=false -commentwidth=false ./...
//
// The other applies commentwidth to every file of every module:
//
//	sdkchecker -commentwidth ./...
package main

import (
	"golang.org/x/tools/go/analysis/multichecker"

	"github.com/supabase/supabase-go/tools/go/sdkchecker/commentwidth"
	"github.com/supabase/supabase-go/tools/go/sdkchecker/doclink"
	"github.com/supabase/supabase-go/tools/go/sdkchecker/unexportedreturn"
)

func main() {
	multichecker.Main(commentwidth.Analyzer, doclink.Analyzer, unexportedreturn.Analyzer)
}
