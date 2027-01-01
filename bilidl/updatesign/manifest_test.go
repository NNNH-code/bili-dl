package updatesign

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
)

func TestSignVerifyAndRejectTamper(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	seed := priv.Seed()
	raw := []byte(`{"schema":1,"version":"1.2.3","tag_name":"v1.2.3","assets":[]}`)
	sig, err := Sign(seed, raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(pub, raw, sig); err != nil {
		t.Fatalf("verify: %v", err)
	}
	tampered := []byte(strings.Replace(string(raw), "1.2.3", "9.9.9", 1))
	if err := Verify(pub, tampered, sig); err == nil {
		t.Fatal("tampered manifest must fail verification")
	}
	if err := Verify(pub, raw, "not-base64"); err == nil {
		t.Fatal("malformed signature must fail")
	}
	if _, err := DecodeSeed("UPDATE_SIGNING_KEY=" + base64.StdEncoding.EncodeToString(seed)); err != nil {
		t.Fatal(err)
	}
}
