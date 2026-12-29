package stripe

import (
	"encoding/hex"
	"strconv"
	"testing"
	"time"

	stripewebhook "github.com/stripe/stripe-go/webhook"
)

func TestVerifyStripeEvent(t *testing.T) {
	secret := "whsec_testsecret"
	payload := []byte(`{"id":"evt_1","type":"payment_intent.succeeded"}`)
	now := time.Now()
	sig := stripewebhook.ComputeSignature(now, payload, secret)
	hdr := "t=" + strconv.FormatInt(now.Unix(), 10) + ",v1=" + hex.EncodeToString(sig)

	event, err := verifyStripeEvent(payload, hdr, secret)
	if err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	if event.ID != "evt_1" {
		t.Fatalf("unexpected event id %q", event.ID)
	}
	if _, err := verifyStripeEvent(payload, hdr, "whsec_wrongsecret"); err == nil {
		t.Fatalf("signature with wrong secret accepted")
	}
	if _, err := verifyStripeEvent(payload, "", secret); err == nil {
		t.Fatalf("missing signature header accepted")
	}
	if _, err := verifyStripeEvent([]byte(`{"id":"evt_2","type":"payment_intent.succeeded"}`), hdr, secret); err == nil {
		t.Fatalf("signature over a different payload accepted")
	}
}
