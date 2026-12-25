package token

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestAccessTokens(t *testing.T) {
	signer := NewSigner([]byte("a secret that is long enough 1234"), "https://nucleus.example")
	session := uuid.New()
	valid, err := signer.Access(uuid.New(), session, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	if parsed, err := signer.Session(valid); err != nil || parsed != session {
		t.Fatalf("got %v, %v", parsed, err)
	}

	expired, _ := signer.Access(uuid.New(), session, time.Now().Add(-time.Hour))
	foreign, _ := NewSigner([]byte("another secret that is long enough"), "https://nucleus.example").Access(uuid.New(), session, time.Now())
	unsigned, _ := jwt.NewWithClaims(jwt.SigningMethodNone, claims{SessionID: session}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	for name, access := range map[string]string{"expired": expired, "foreign": foreign, "unsigned": unsigned, "empty": ""} {
		if _, err := signer.Session(access); err == nil {
			t.Errorf("%s token was accepted", name)
		}
	}
}
