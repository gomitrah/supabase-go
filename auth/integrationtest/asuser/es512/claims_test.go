package es512

import (
	"errors"
	"testing"

	"github.com/supabase/supabase-go/auth"
	"github.com/supabase/supabase-go/integration-testing/testkit"
)

// TestGetClaimsVerifiesES512Token signs up a real user and verifies the issued access token locally
// against the stack's published signing key, which is on the P-521 curve.
func TestGetClaimsVerifiesES512Token(t *testing.T) {
	projectURL, apiKey := testkit.Credentials(t)
	user := testkit.SignUpUser(t, projectURL, apiKey)
	client := newAuthClient(t)

	result, err := client.GetClaims(t.Context(), user.AccessToken)
	if err != nil {
		t.Fatalf("GetClaims: %v", err)
	}
	claims, header := result.Claims(), result.Header()
	if header.Algorithm() != "ES512" || header.KeyID() == "" {
		t.Errorf("header = (%q, kid %q), want ES512 with a key id", header.Algorithm(), header.KeyID())
	}
	if claims.Subject() != user.ID {
		t.Errorf("Subject = %q, want %q", claims.Subject(), user.ID)
	}
}

// TestGetClaimsRejectsTamperedES512Token proves local verification rejects a token whose signature
// is wrong, as a forged token's would be: a real token whose signature has been altered fails
// against the published key rather than being accepted.
func TestGetClaimsRejectsTamperedES512Token(t *testing.T) {
	projectURL, apiKey := testkit.Credentials(t)
	user := testkit.SignUpUser(t, projectURL, apiKey)
	client := newAuthClient(t)

	// The last character of an ES512 signature holds the low bits of s, so altering it leaves r and
	// s in range and the signature wrong.
	tampered := []byte(user.AccessToken)
	if last := len(tampered) - 1; tampered[last] == 'A' {
		tampered[last] = 'B'
	} else {
		tampered[last] = 'A'
	}

	_, err := client.GetClaims(t.Context(), string(tampered))
	if !errors.Is(err, auth.ErrInvalidSignature) {
		t.Errorf("GetClaims(tampered) = %v, want ErrInvalidSignature", err)
	}
}
