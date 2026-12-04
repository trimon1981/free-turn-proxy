package vkauth

import (
	"bytes"
	"testing"
	"runtime"
)

func TestSessionProtectionRoundTrip(t *testing.T) {
	plain := []byte(`{"cookies":"remixsid=secret","ua":"test-agent"}`)
	protected, err := protectSessionData(plain)
	if err != nil { t.Fatal(err) }
	if runtime.GOOS == "windows" && bytes.Equal(protected, plain) { t.Fatal("protected session unexpectedly equals plaintext") }
	restored, err := unprotectSessionData(protected)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(restored, plain) { t.Fatalf("round trip mismatch: %q", restored) }
}

func TestSessionProtectionAcceptsLegacyPlaintext(t *testing.T) {
	plain := []byte(`{"cookies":"remixsid=legacy"}`)
	restored, err := unprotectSessionData(plain)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(restored, plain) { t.Fatalf("legacy payload changed: %q", restored) }
}
