// Package clilogin signs in the Keysy CLI. A signed-in user authorizes a login in the dashboard and
// gets a short code. The CLI exchanges that code and its PKCE verifier for a static token.
package clilogin

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	// MaxFailedAttempts is how many wrong codes end a login. The database checks the same limit.
	MaxFailedAttempts = 5
	// TokenIdleDays matches the delete-idle-cli-tokens job and the web session limit.
	TokenIdleDays = 30
	tokenPrefix   = "keysy_cli_"
	// codeAlphabet has no vowels or digits, so a code spells no word and has no look-alikes (RFC 8628, section 6.1).
	codeAlphabet = "BCDFGHJKLMNPQRSTVWXZ"
	codeLength   = 8
)

var (
	// ErrLoginUsed means the challenge was already authorized.
	ErrLoginUsed = errors.New("cli login already authorized")
	// ErrLoginNotFound covers a missing, used, expired, and locked login.
	ErrLoginNotFound = errors.New("cli login not found")
	ErrWrongCode     = errors.New("cli login code is wrong")
)

// Authorization is what the dashboard shows after the user selects Authorize.
type Authorization struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type Store struct {
	DB *gorm.DB
	// CodeKey keys the code hashes. NewCodeKey derives it.
	CodeKey []byte
}

// NewCodeKey derives a separate key, so the cookie key has only one use.
func NewCodeKey(cookieKey []byte) []byte {
	key, err := hkdf.Key(sha256.New, cookieKey, nil, "keysy cli login code", sha256.Size)
	if err != nil {
		panic(err) // Only an invalid length can fail.
	}
	return key
}

// newCode returns a code such as WDJB-MJHT.
func newCode() (string, error) {
	var code strings.Builder
	for i := range codeLength {
		if i == codeLength/2 {
			code.WriteByte('-')
		}
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(codeAlphabet))))
		if err != nil {
			return "", err
		}
		code.WriteByte(codeAlphabet[n.Int64()])
	}
	return code.String(), nil
}

// hashCode ignores case, spaces, and dashes, because people can type the code.
func (s Store) hashCode(challenge, code string) []byte {
	code = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))
	mac := hmac.New(sha256.New, s.CodeKey)
	mac.Write([]byte(challenge + "." + code))
	return mac.Sum(nil)
}

func challengeOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func newToken() string {
	random := make([]byte, 32)
	rand.Read(random) // Never returns an error.
	return tokenPrefix + base64.RawURLEncoding.EncodeToString(random)
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// stringField returns "" for a missing field or a value that is not a string.
func stringField(fields map[string]json.RawMessage, name string) string {
	var value string
	if json.Unmarshal(fields[name], &value) != nil {
		return ""
	}
	return value
}
