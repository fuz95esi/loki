package totp

import (
	"bytes"
	"encoding/base32"
	"strings"
	"testing"
	"time"
)

func TestRFC6238SHA1Vectors(t *testing.T) {
	// RFC 6238 Appendix B SHA-1 secret ("12345678901234567890"), truncated to 6 digits.
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))

	cases := []struct {
		unix int64
		want string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1234567890, "005924"},
		{2000000000, "279037"},
	}

	for _, tc := range cases {
		got, _, err := CodeAt(secret, time.Unix(tc.unix, 0).UTC())
		if err != nil {
			t.Fatalf("CodeAt(%d) error: %v", tc.unix, err)
		}
		if got != tc.want {
			t.Fatalf("CodeAt(%d) = %q, want %q", tc.unix, got, tc.want)
		}
	}
}

func TestGenerateFormatURIAndQR(t *testing.T) {
	secret, err := GenerateSecret()
	if err != nil {
		t.Fatalf("GenerateSecret: %v", err)
	}
	if len(secret) != 32 {
		t.Fatalf("expected 32-char Base32 secret for 20 bytes, got %d (%q)", len(secret), secret)
	}
	formatted := FormatSecret(secret)
	if !strings.Contains(formatted, " ") || NormalizeSecret(formatted) != secret {
		t.Fatalf("FormatSecret roundtrip failed: %q -> %q", secret, formatted)
	}

	uri := BuildURI("Loki", "Mac", secret)
	if !strings.HasPrefix(uri, "otpauth://totp/Loki:Mac?") {
		t.Fatalf("unexpected URI: %q", uri)
	}
	if !strings.Contains(uri, "secret="+secret) || !strings.Contains(uri, "issuer=Loki") {
		t.Fatalf("URI missing expected params: %q", uri)
	}

	png, err := EncodeQRPNG(uri, 220)
	if err != nil {
		t.Fatalf("EncodeQRPNG: %v", err)
	}
	if !bytes.HasPrefix(png, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		t.Fatalf("expected valid PNG header")
	}
}

func TestVerifySkewFormatAndReplay(t *testing.T) {
	secret, err := GenerateSecret()
	if err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1_700_000_010, 0).UTC()
	prevCode, prevStep, err := CodeAt(secret, base.Add(-Period*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	currCode, currStep, err := CodeAt(secret, base)
	if err != nil {
		t.Fatal(err)
	}
	nextCode, nextStep, err := CodeAt(secret, base.Add(Period*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	farCode, _, err := CodeAt(secret, base.Add(2*Period*time.Second))
	if err != nil {
		t.Fatal(err)
	}

	// Accepts spaces in code and ±1 skew.
	spaced := currCode[:3] + " " + currCode[3:]
	if step, ok := Verify(secret, spaced, base, DefaultSkew, 0); !ok || step != currStep {
		t.Fatalf("expected spaced current code accepted at step %d, got step=%d ok=%v", currStep, step, ok)
	}
	if step, ok := Verify(secret, prevCode, base, DefaultSkew, 0); !ok || step != prevStep {
		t.Fatalf("expected -1 skew accepted at step %d, got step=%d ok=%v", prevStep, step, ok)
	}
	if step, ok := Verify(secret, nextCode, base, DefaultSkew, 0); !ok || step != nextStep {
		t.Fatalf("expected +1 skew accepted at step %d, got step=%d ok=%v", nextStep, step, ok)
	}

	// Rejects ±2 skew and malformed codes.
	if _, ok := Verify(secret, farCode, base, DefaultSkew, 0); ok {
		t.Fatalf("expected +2 skew rejected")
	}
	for _, bad := range []string{"", "12345", "1234567", "12345a"} {
		if _, ok := Verify(secret, bad, base, DefaultSkew, 0); ok {
			t.Fatalf("expected malformed code %q rejected", bad)
		}
	}

	// Single-use replay protection: step <= lastUsedStep must be rejected.
	if _, ok := Verify(secret, currCode, base, DefaultSkew, currStep); ok {
		t.Fatalf("expected replay of current step %d rejected", currStep)
	}
	if _, ok := Verify(secret, prevCode, base, DefaultSkew, currStep); ok {
		t.Fatalf("expected older step %d rejected when lastUsedStep=%d", prevStep, currStep)
	}
	if step, ok := Verify(secret, nextCode, base, DefaultSkew, currStep); !ok || step != nextStep {
		t.Fatalf("expected newer step %d accepted when lastUsedStep=%d", nextStep, currStep)
	}
}
