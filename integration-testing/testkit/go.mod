// Fixtures shared by the adjacent integrationtest modules: the local stack's
// credentials and end-user signup. Its es512-signing-key command makes the
// signing key of the stack under integration-testing/supabase-es512. Never
// published and outside the go.work workspace; its consumers resolve it with a
// replace directive.
module github.com/supabase/supabase-go/integration-testing/testkit

go 1.26
