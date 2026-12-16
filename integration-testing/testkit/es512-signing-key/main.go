// Command es512-signing-key prints a new signing key for a local Supabase stack, in the form of the
// file that the Supabase CLI's auth.signing_keys_path setting names: a JSON array holding one JWK.
// The key is a private key on the P-521 curve, marked for signing and verifying with ES512.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
)

func main() {
	if err := printSigningKeysFile(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// printSigningKeysFile generates the key and prints the file's content to standard output.
func printSigningKeysFile() error {
	privateKey, err := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	if err != nil {
		return fmt.Errorf("generating the key: %w", err)
	}
	scalar, err := privateKey.Bytes()
	if err != nil {
		return fmt.Errorf("encoding the private key: %w", err)
	}
	// The SEC 1 uncompressed point: one form byte, then the two coordinates at the curve's fixed
	// width, which is the width a JWK requires.
	point, err := privateKey.PublicKey.Bytes()
	if err != nil {
		return fmt.Errorf("encoding the public key: %w", err)
	}
	coordinateSize := (len(point) - 1) / 2

	encode := base64.RawURLEncoding.EncodeToString
	key := map[string]any{
		"kty":     "EC",
		"crv":     "P-521",
		"x":       encode(point[1 : 1+coordinateSize]),
		"y":       encode(point[1+coordinateSize:]),
		"d":       encode(scalar),
		"kid":     rand.Text(),
		"alg":     "ES512",
		"use":     "sig",
		"key_ops": []string{"sign", "verify"},
	}
	return json.NewEncoder(os.Stdout).Encode([]map[string]any{key})
}
