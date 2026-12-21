// Package sshsig verifies signatures made with SSH keys by "ssh-keygen -Y sign".
//
// See https://github.com/openssh/openssh-portable/blob/master/PROTOCOL.sshsig
// for the format.
package sshsig

import (
	"bytes"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/pem"
	"errors"
	"fmt"

	"golang.org/x/crypto/ssh"
)

const magic = "SSHSIG"

// Verify checks an armored signature of message, and returns the key that made
// it. It's up to the caller to decide whether to trust that key.
//
// The namespace says what the signature is for, and must be the one it was made
// with. It keeps a signature for one purpose from being used for another.
func Verify(message, armored []byte, namespace string) (ssh.PublicKey, error) {
	block, _ := pem.Decode(armored)
	if block == nil || block.Type != "SSH SIGNATURE" {
		return nil, errors.New("sshsig: not an SSH signature")
	}
	blob, ok := bytes.CutPrefix(block.Bytes, []byte(magic))
	if !ok {
		return nil, errors.New("sshsig: not an SSH signature")
	}
	var sig struct {
		Version       uint32
		PublicKey     []byte
		Namespace     string
		Reserved      string
		HashAlgorithm string
		Signature     []byte
	}
	if err := ssh.Unmarshal(blob, &sig); err != nil {
		return nil, fmt.Errorf("sshsig: %w", err)
	}
	if sig.Version != 1 {
		return nil, fmt.Errorf("sshsig: unsupported version %d", sig.Version)
	}
	if namespace == "" || sig.Namespace != namespace {
		return nil, fmt.Errorf("sshsig: signature is for %q, not %q", sig.Namespace, namespace)
	}

	key, err := ssh.ParsePublicKey(sig.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("sshsig: %w", err)
	}
	if err := CheckKey(key); err != nil {
		return nil, err
	}
	var signature ssh.Signature
	if err := ssh.Unmarshal(sig.Signature, &signature); err != nil {
		return nil, fmt.Errorf("sshsig: %w", err)
	}
	// The format doesn't allow RSA with SHA-1, which is the "ssh-rsa" algorithm.
	if signature.Format == ssh.KeyAlgoRSA {
		return nil, errors.New("sshsig: RSA signatures must use SHA-2")
	}

	var hash []byte
	switch sig.HashAlgorithm {
	case "sha256":
		sum := sha256.Sum256(message)
		hash = sum[:]
	case "sha512":
		sum := sha512.Sum512(message)
		hash = sum[:]
	default:
		return nil, fmt.Errorf("sshsig: unsupported hash %q", sig.HashAlgorithm)
	}
	signed := append([]byte(magic), ssh.Marshal(struct {
		Namespace     string
		Reserved      string
		HashAlgorithm string
		Hash          []byte
	}{sig.Namespace, sig.Reserved, sig.HashAlgorithm, hash})...)
	if err := key.Verify(signed, &signature); err != nil {
		return nil, errors.New("sshsig: signature doesn't match the message")
	}
	return key, nil
}

// CheckKey returns an error if signatures by key can't be trusted, because its
// type is weak or not supported.
func CheckKey(key ssh.PublicKey) error {
	switch key.Type() {
	case ssh.KeyAlgoED25519, ssh.KeyAlgoSKED25519, ssh.KeyAlgoSKECDSA256,
		ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521:
		return nil
	case ssh.KeyAlgoRSA:
		if k, ok := key.(ssh.CryptoPublicKey); ok {
			if k, ok := k.CryptoPublicKey().(*rsa.PublicKey); ok && k.N.BitLen() >= 2048 {
				return nil
			}
		}
		return errors.New("sshsig: RSA keys must have at least 2048 bits")
	}
	return fmt.Errorf("sshsig: unsupported key type %q", key.Type())
}
