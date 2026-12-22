package main

import (
	"crypto/rand"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("random source unavailable") }

func TestPublicKey(t *testing.T) {
	text, err := publicKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(text))
	if err != nil || key.Type() != ssh.KeyAlgoED25519 || len(options) != 0 ||
		len(rest) != 0 || strings.Contains(text, "PRIVATE KEY") {
		t.Fatal("expected only an Ed25519 public key")
	}
}

func TestPublicKeyRandomnessFailure(t *testing.T) {
	if _, err := publicKey(failingReader{}); err == nil {
		t.Fatal("random source failure must be reported")
	}
}
