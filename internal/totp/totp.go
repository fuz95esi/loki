package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

const (
	Period      = 30
	Digits      = 6
	DefaultSkew = 1
	SecretBytes = 20
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateSecret returns a cryptographically random 160-bit Base32 secret without padding.
func GenerateSecret() (string, error) {
	buf := make([]byte, SecretBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate TOTP secret: %w", err)
	}
	return base32NoPad.EncodeToString(buf), nil
}

// NormalizeSecret strips whitespace and hyphens and uppercases a Base32 secret.
func NormalizeSecret(secret string) string {
	var b strings.Builder
	b.Grow(len(secret))
	for _, r := range secret {
		if r == ' ' || r == '-' || r == '\t' || r == '\n' || r == '\r' {
			continue
		}
		b.WriteRune(r)
	}
	return strings.ToUpper(strings.TrimRight(b.String(), "="))
}

// FormatSecret groups a normalized Base32 secret into 4-character chunks separated by spaces.
func FormatSecret(secret string) string {
	norm := NormalizeSecret(secret)
	if norm == "" {
		return ""
	}
	var parts []string
	for i := 0; i < len(norm); i += 4 {
		end := i + 4
		if end > len(norm) {
			end = len(norm)
		}
		parts = append(parts, norm[i:end])
	}
	return strings.Join(parts, " ")
}

// BuildURI builds an otpauth://totp URI compatible with standard authenticator apps.
func BuildURI(issuer, account, secret string) string {
	norm := NormalizeSecret(secret)
	label := url.PathEscape(issuer) + ":" + url.PathEscape(account)
	q := url.Values{}
	q.Set("secret", norm)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprintf("%d", Digits))
	q.Set("period", fmt.Sprintf("%d", Period))
	return fmt.Sprintf("otpauth://totp/%s?%s", label, q.Encode())
}

// CodeAt computes the 6-digit RFC 6238 SHA-1 TOTP code and time step for t.
func CodeAt(secret string, t time.Time) (string, int64, error) {
	norm := NormalizeSecret(secret)
	if norm == "" {
		return "", 0, fmt.Errorf("empty TOTP secret")
	}
	key, err := base32NoPad.DecodeString(norm)
	if err != nil {
		return "", 0, fmt.Errorf("decode TOTP secret: %w", err)
	}
	step := t.Unix() / Period
	return codeForStep(key, step), step, nil
}

func codeForStep(key []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))

	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	binCode := (int(sum[offset]&0x7f) << 24) |
		(int(sum[offset+1]&0xff) << 16) |
		(int(sum[offset+2]&0xff) << 8) |
		int(sum[offset+3]&0xff)
	otp := binCode % 1_000_000
	return fmt.Sprintf("%06d", otp)
}

func normalizeCode(code string) (string, bool) {
	var b strings.Builder
	b.Grow(Digits)
	for _, r := range code {
		if r == ' ' || r == '-' || r == '\t' || r == '\n' || r == '\r' {
			continue
		}
		if r < '0' || r > '9' {
			return "", false
		}
		b.WriteRune(r)
	}
	s := b.String()
	if len(s) != Digits {
		return "", false
	}
	return s, true
}

// Verify checks code against secret within ±skew steps of now, rejecting steps <= lastUsedStep.
func Verify(secret, code string, now time.Time, skew int, lastUsedStep int64) (int64, bool) {
	normSecret := NormalizeSecret(secret)
	if normSecret == "" {
		return 0, false
	}
	key, err := base32NoPad.DecodeString(normSecret)
	if err != nil {
		return 0, false
	}
	cleanCode, ok := normalizeCode(code)
	if !ok {
		return 0, false
	}
	if skew < 0 {
		skew = 0
	}

	nowStep := now.Unix() / Period
	for offset := -skew; offset <= skew; offset++ {
		step := nowStep + int64(offset)
		if step < 0 || step <= lastUsedStep {
			continue
		}
		expected := codeForStep(key, step)
		if subtle.ConstantTimeCompare([]byte(cleanCode), []byte(expected)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// EncodeQRPNG renders uri as a PNG QR code of size x size pixels.
func EncodeQRPNG(uri string, size int) ([]byte, error) {
	return qrcode.Encode(uri, qrcode.Medium, size)
}
