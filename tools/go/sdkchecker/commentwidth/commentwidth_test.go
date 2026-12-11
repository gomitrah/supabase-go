package commentwidth_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/supabase/supabase-go/tools/go/sdkchecker/commentwidth"
)

func TestAnalyzer(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), commentwidth.Analyzer, "width")
}
