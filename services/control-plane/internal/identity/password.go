package identity

import (
	"errors"

	"golang.org/x/crypto/bcrypt"
)

const MaxBcryptPasswordBytes = 72

var ErrPasswordTooLong = errors.New("password exceeds 72-byte bcrypt limit")

// HashPassword returns a bcrypt hash of password, rejecting inputs > 72 bytes.
func HashPassword(password string) (string, error) {
	if len(password) > MaxBcryptPasswordBytes {
		return "", ErrPasswordTooLong
	}
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// VerifyPassword checks whether plaintext matches the bcrypt hash.
// Rejects empty or >72-byte passwords to prevent bcrypt truncation or DoS.
func VerifyPassword(hash, password string) bool {
	if hash == "" || password == "" || len(password) > MaxBcryptPasswordBytes {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}
