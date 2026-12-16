// Package es512 exercises the auth module against the live local Supabase stack that
// scripts/integration-test.sh starts from integration-testing/supabase-es512, as a signed-in user:
// every client here holds the publishable key, and the secret key is absent from the package's
// environment.
//
// That stack's Auth server signs access tokens with ES512 and does not accept them. A test here can
// verify an access token and cannot send one back to the Auth server.
package es512

import (
	"testing"

	"github.com/supabase/supabase-go/auth"
	"github.com/supabase/supabase-go/integration-testing/testkit"
)

// newAuthClient wires an Auth client at the local Supabase stack.
func newAuthClient(t *testing.T) *auth.Client {
	t.Helper()
	projectURL, apiKey := testkit.Credentials(t)
	client, err := auth.New(projectURL, apiKey)
	if err != nil {
		t.Fatalf("auth.New: %v", err)
	}
	return client
}
