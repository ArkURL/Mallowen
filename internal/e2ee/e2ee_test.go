package e2ee

import (
	"bytes"
	"testing"
)

func TestKeyEnvelopeAndData(t *testing.T) {
	workspace, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	priv, pub, err := GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := SealEnvelope(workspace, pub)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains([]byte(sealed), workspace) {
		t.Fatal("envelope contains the raw key")
	}
	opened, err := OpenEnvelope(sealed, priv)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(opened, workspace) {
		t.Fatal("opened key differs from workspace key")
	}
	_, otherPriv, err := GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenEnvelope(sealed, otherPriv); err == nil {
		t.Fatal("another private key opened the envelope")
	}

	plaintext := []byte("secret todo title")
	ct, err := Encrypt(workspace, plaintext)
	if err != nil {
		t.Fatal(err)
	}
	if !IsEncrypted(ct) || bytes.Contains(ct, plaintext) {
		t.Fatal("ciphertext is not encrypted")
	}
	got, err := Decrypt(workspace, ct)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("decrypted = %q", got)
	}
	otherKey, _ := GenerateKey()
	if _, err := Decrypt(otherKey, ct); err == nil {
		t.Fatal("wrong key decrypted ciphertext")
	}
	if BlobKey(workspace, "abc") == BlobKey(otherKey, "abc") {
		t.Fatal("blob keys do not depend on the workspace key")
	}
}

func TestKeyringRotationAndSeal(t *testing.T) {
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	ring := NewKeyring(1, key)
	oldCipher, err := ring.Encrypt([]byte("before rotation"))
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := ring.Rotate(2)
	if err != nil {
		t.Fatal(err)
	}
	if rotated.Version != 2 || len(rotated.Keys) != 2 {
		t.Fatalf("rotated = %+v", rotated)
	}
	if out, err := rotated.Decrypt(oldCipher); err != nil || string(out) != "before rotation" {
		t.Fatalf("old ciphertext after rotation = %q, %v", out, err)
	}
	newCipher, err := rotated.Encrypt([]byte("after rotation"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ring.Decrypt(newCipher); err == nil {
		t.Fatal("old keyring decrypted new ciphertext")
	}
	parsed, err := ParseKeyring(rotated.String())
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Version != 2 || len(parsed.Keys) != 2 {
		t.Fatalf("parsed keyring = %+v", parsed)
	}
	if _, err := ParseKeyring(`{"version":1,"keys":["bad"]}`); err == nil {
		t.Fatal("malformed keyring parsed")
	}

	priv, pub, err := GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := rotated.Seal(pub)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := OpenKeyring(sealed, priv)
	if err != nil {
		t.Fatal(err)
	}
	if opened.Version != rotated.Version || len(opened.Keys) != len(rotated.Keys) {
		t.Fatalf("opened keyring = %+v", opened)
	}
	if _, err := OpenKeyring(sealed, "not-a-key"); err == nil {
		t.Fatal("invalid private key opened the keyring")
	}
	oldBlob, err := ring.BlobKey("abc")
	if err != nil {
		t.Fatal(err)
	}
	newBlob, err := rotated.BlobKey("abc")
	if err != nil {
		t.Fatal(err)
	}
	if oldBlob == newBlob {
		t.Fatal("blob key did not change after rotation")
	}
	keys, err := rotated.BlobKeys("abc")
	if err != nil || len(keys) != 2 || keys[0] != newBlob || keys[1] != oldBlob {
		t.Fatalf("blob keys = %v, %v", keys, err)
	}
}

func TestKeyringVerifyRotation(t *testing.T) {
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	ring := NewKeyring(1, key)
	rotated, err := ring.Rotate(2)
	if err != nil {
		t.Fatal(err)
	}
	if err := rotated.VerifyRotation(ring); err != nil {
		t.Fatalf("valid rotation rejected: %v", err)
	}
	// A fresh keyring from an attacker or relay does not contain the old key.
	otherKey, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	forged := NewKeyring(2, otherKey)
	if err := forged.VerifyRotation(ring); err == nil {
		t.Fatal("forged keyring passed rotation verification")
	}
	// Bumping the version without rotating the key is rejected.
	same := NewKeyring(2, key)
	if err := same.VerifyRotation(ring); err == nil {
		t.Fatal("unchanged current key passed rotation verification")
	}
	// Same version is not a rotation.
	if err := NewKeyring(1, otherKey).VerifyRotation(ring); err == nil {
		t.Fatal("same version passed rotation verification")
	}
	if err := rotated.VerifyRotation(nil); err == nil {
		t.Fatal("nil previous keyring passed rotation verification")
	}
}
