package token

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	AccessLifetime = 15 * time.Minute
	audience       = "nucleus"
	secretLength   = 32
)

type Signer struct {
	secret []byte
	issuer string
}

type claims struct {
	SessionID uuid.UUID `json:"sid"`
	jwt.RegisteredClaims
}

func NewSigner(secret []byte, issuer string) Signer {
	return Signer{secret: secret, issuer: issuer}
}

func (signer Signer) Access(userID, sessionID uuid.UUID, now time.Time) (string, error) {
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		SessionID: sessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    signer.issuer,
			Audience:  jwt.ClaimStrings{audience},
			Subject:   userID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(AccessLifetime)),
		},
	}).SignedString(signer.secret)
}

func (signer Signer) Session(access string) (uuid.UUID, error) {
	var parsed claims
	_, err := jwt.ParseWithClaims(access, &parsed, func(*jwt.Token) (any, error) { return signer.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(signer.issuer),
		jwt.WithAudience(audience),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return uuid.Nil, err
	}

	if parsed.SessionID == uuid.Nil {
		return uuid.Nil, errors.New("access token has no session")
	}

	return parsed.SessionID, nil
}

func Random() string {
	content := make([]byte, secretLength)
	rand.Read(content)
	return base64.RawURLEncoding.EncodeToString(content)
}

func Hash(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

func Challenge(verifier string) string {
	return base64.RawURLEncoding.EncodeToString(Hash(verifier))
}
