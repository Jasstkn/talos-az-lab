package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"os"

	"golang.org/x/crypto/ssh"
)

func publicKey(random io.Reader) (string, error) {
	public, private, err := ed25519.GenerateKey(random)
	if err != nil {
		return "", err
	}
	clear(private)
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		return "", err
	}
	return string(ssh.MarshalAuthorizedKey(key)), nil
}

func main() {
	key, err := publicKey(rand.Reader)
	if err != nil {
		fmt.Fprintln(os.Stderr, "generate provisioning public key:", err)
		os.Exit(1)
	}
	if _, err := fmt.Print(key); err != nil {
		fmt.Fprintln(os.Stderr, "write provisioning public key:", err)
		os.Exit(1)
	}
}
