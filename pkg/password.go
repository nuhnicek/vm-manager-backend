package pkg

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// PasswordCost is the bcrypt work factor for new hashes.
const PasswordCost = 12

// HashPassword returns a bcrypt hash for storing a new or changed password.
func HashPassword(password string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(password), PasswordCost)
	if err != nil {
		return "", err
	}
	return string(h), nil
}

// VerifyPassword checks a password against a stored hash.
//
// It accepts bcrypt hashes and, for accounts created before bcrypt was introduced,
// legacy unsalted SHA-256 hex hashes. needsUpgrade is true when the password matched
// a legacy hash (or a bcrypt hash with a lower cost), so the caller can re-hash it.
func VerifyPassword(stored, password string) (ok bool, needsUpgrade bool) {
	if isBcrypt(stored) {
		if bcrypt.CompareHashAndPassword([]byte(stored), []byte(password)) != nil {
			return false, false
		}
		cost, err := bcrypt.Cost([]byte(stored))
		return true, err == nil && cost < PasswordCost
	}
	legacy := SHA256(password)
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(stored)), []byte(legacy)) == 1 {
		return true, true
	}
	return false, false
}

func isBcrypt(h string) bool {
	return strings.HasPrefix(h, "$2a$") || strings.HasPrefix(h, "$2b$") || strings.HasPrefix(h, "$2y$")
}

// NewSessionToken returns a 256-bit random token encoded as hex.
func NewSessionToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
