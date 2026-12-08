package blobs

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ErrInvalidToken means a blob token is malformed, signed with another key, minted for another
// hash, or expired.
var ErrInvalidToken = errors.New("blobs: invalid token")

// minTokenKey is the shortest key MintToken and CheckToken take.
const minTokenKey = 16

// MintToken returns a token that lets subject read h until exp, signed with key, which needs at
// least 16 bytes. The token is safe in a URL query, and AllowToken reads it from "?t=". An app
// mints one per blob it hands a client, for instance on the call that lists the hashes, and
// keeps key secret: anyone holding it can mint tokens.
func MintToken(key []byte, h Hash, subject string, exp time.Time) (string, error) {
	if len(key) < minTokenKey {
		return "", fmt.Errorf("blobs: a token key needs at least %d bytes", minTokenKey)
	}
	if _, err := hexOf(h); err != nil {
		return "", err
	}
	sec := strconv.FormatInt(exp.Unix(), 10)
	enc := base64.RawURLEncoding
	return enc.EncodeToString([]byte(subject)) + "." + sec + "." + enc.EncodeToString(sign(key, h, subject, sec)), nil
}

// CheckToken returns the subject a token from MintToken names, if key signed it for h and it
// hasn't expired at now. Otherwise it returns ErrInvalidToken.
func CheckToken(key []byte, h Hash, token string, now time.Time) (string, error) {
	parts := strings.Split(token, ".")
	if len(key) < minTokenKey || len(parts) != 3 {
		return "", ErrInvalidToken
	}
	enc := base64.RawURLEncoding
	subject, err1 := enc.DecodeString(parts[0])
	exp, err2 := strconv.ParseInt(parts[1], 10, 64)
	mac, err3 := enc.DecodeString(parts[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return "", ErrInvalidToken
	}
	if !hmac.Equal(mac, sign(key, h, string(subject), parts[1])) || !now.Before(time.Unix(exp, 0)) {
		return "", ErrInvalidToken
	}
	return string(subject), nil
}

// AllowToken returns an Allow for HandlerOptions that requires a token from MintToken, under key,
// in the request's "t" query parameter.
func AllowToken(key []byte) func(r *http.Request, h Hash) error {
	return func(r *http.Request, h Hash) error {
		_, err := CheckToken(key, h, r.URL.Query().Get("t"), time.Now())
		return err
	}
}

func sign(key []byte, h Hash, subject, exp string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("goapplib-blob-token\x00" + string(h) + "\x00" + subject + "\x00" + exp))
	return m.Sum(nil)
}
