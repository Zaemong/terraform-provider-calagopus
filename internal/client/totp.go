package client

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"strings"
	"time"
)

// totpStep is the TOTP time step. The panel uses totp-rs with SHA-1, 6 digits and
// 30-second steps (shared/src/models/user/mod.rs, User::totp).
const totpStep = 30 * time.Second

// TOTPCode returns the 6-digit RFC 6238 code for secret at time t. secret is the
// base32 string the panel shows when two-factor authentication is set up; spaces,
// lower case and padding are accepted.
func TOTPCode(secret string, t time.Time) (string, error) {
	key, err := decodeTOTPSecret(secret)
	if err != nil {
		return "", err
	}
	return hotp(key, uint64(t.Unix())/uint64(totpStep/time.Second)), nil
}

func decodeTOTPSecret(secret string) ([]byte, error) {
	s := strings.ToUpper(strings.ReplaceAll(secret, " ", ""))
	s = strings.TrimRight(s, "=")
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("TOTP secret is not valid base32: %w", err)
	}
	if len(key) == 0 {
		return nil, fmt.Errorf("TOTP secret is empty")
	}
	return key, nil
}

// hotp is RFC 4226 with SHA-1 and 6 digits.
func hotp(key []byte, counter uint64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	code := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", code%1_000_000)
}
