package bitbucket

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestVerifyBitbucketSignature(t *testing.T) {
	secret := "test-hook-secret"
	body := []byte(`{"push":{"changes":[]}}`)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	valid := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	if err := verifyBitbucketSignature(secret, valid, body); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	if err := verifyBitbucketSignature(secret, valid, []byte(`{"push":{"changes":[1]}}`)); err == nil {
		t.Fatalf("signature over a different body accepted")
	}
	if err := verifyBitbucketSignature("wrong-secret", valid, body); err == nil {
		t.Fatalf("signature with wrong secret accepted")
	}
	if err := verifyBitbucketSignature(secret, "", body); err == nil {
		t.Fatalf("missing signature header accepted")
	}
	if err := verifyBitbucketSignature(secret, "sha1=abcd", body); err == nil {
		t.Fatalf("non-sha256 signature header accepted")
	}
	if err := verifyBitbucketSignature(secret, "sha256=zz", body); err == nil {
		t.Fatalf("malformed signature accepted")
	}
}
