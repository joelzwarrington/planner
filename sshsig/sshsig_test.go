package sshsig

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestVerify(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip(err)
	}
	for _, keyType := range []string{"ed25519", "ecdsa", "rsa"} {
		t.Run(keyType, func(t *testing.T) {
			name := filepath.Join(t.TempDir(), "key")
			if out, err := exec.Command("ssh-keygen", "-q", "-t", keyType, "-N", "", "-f", name).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			cmd := exec.Command("ssh-keygen", "-Y", "sign", "-f", name, "-n", "test")
			cmd.Stdin = bytes.NewReader([]byte("hello"))
			sig, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(name + ".pub")
			if err != nil {
				t.Fatal(err)
			}
			want, _, _, _, err := ssh.ParseAuthorizedKey(data)
			if err != nil {
				t.Fatal(err)
			}

			key, err := Verify([]byte("hello"), sig, "test")
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(key.Marshal(), want.Marshal()) {
				t.Error("got a different key")
			}
			if _, err := Verify([]byte("goodbye"), sig, "test"); err == nil {
				t.Error("verified another message")
			}
			if _, err := Verify([]byte("hello"), sig, "other"); err == nil {
				t.Error("verified another namespace")
			}
			if _, err := Verify([]byte("hello"), sig[:len(sig)/2], "test"); err == nil {
				t.Error("verified part of a signature")
			}
		})
	}
}
