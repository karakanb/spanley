package spanley

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
)

const (
	PrefixDeviceToken     = "spanley_dev_"
	PrefixEnrollmentToken = "spanley_enr_"
	PrefixDeviceCode      = "spanley_dc_"
)

func GenerateToken(prefix string) (raw string, tokenPrefix string, tokenHash string, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return "", "", "", err
	}
	raw = prefix + hex.EncodeToString(b)
	tokenPrefix = raw[:min(len(raw), 18)]
	tokenHash = HashToken(raw)
	return raw, tokenPrefix, tokenHash, nil
}

func GenerateHex(bytesLen int) (string, error) {
	b := make([]byte, bytesLen)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// GenerateUserCode creates a human-friendly 8-char code formatted as XXXX-XXXX without ambiguous glyphs.
func GenerateUserCode() (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	chars := make([]byte, 8)
	for i := range chars {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		chars[i] = alphabet[n.Int64()]
	}
	return fmt.Sprintf("%s-%s", string(chars[:4]), string(chars[4:])), nil
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

func Slugify(input string) string {
	input = strings.ToLower(strings.TrimSpace(input))
	var b strings.Builder
	prevDash := false
	for _, r := range input {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "workspace"
	}
	return out
}
