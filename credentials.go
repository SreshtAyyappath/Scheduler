package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"os"
	"strings"
)

func vault(version string) cipher.AEAD {
	b, e := hex.DecodeString(os.Getenv("MASTER_KEY_" + version))
	require(e == nil && len(b) == 32, "Missing encryption key version "+version)
	block, e := aes.NewCipher(b)
	check(e)
	a, e := cipher.NewGCM(block)
	check(e)
	return a
}

// A host change must never forward a grant issued for a different Execute installation.
func credentialScope(u, kind, version string) []byte {
	scope := []string{u, kind, version}
	if kind == "execute" {
		scope = append(scope, os.Getenv("EXECUTE_ORIGIN"))
	}
	return bytesOf(scope)
}
func seal(u, kind, key string) string {
	v := env("KEY_VERSION", "1")
	a := vault(v)
	n := make([]byte, a.NonceSize())
	rand.Read(n)
	return v + "." + hex.EncodeToString(a.Seal(n, n, []byte(key), credentialScope(u, kind, v)))
}
func reveal(u, kind, value string) string {
	v, s, ok := strings.Cut(value, ".")
	require(ok, "Configure credentials first")
	a := vault(v)
	b, e := hex.DecodeString(s)
	n := a.NonceSize()
	require(e == nil && len(b) > n, "Invalid ciphertext")
	p, e := a.Open(nil, b[:n], b[n:], credentialScope(u, kind, v))
	require(e == nil, "Credential unavailable")
	return string(p)
}
