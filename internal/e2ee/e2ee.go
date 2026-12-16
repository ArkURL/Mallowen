// Package e2ee implements the end-to-end encryption primitives used by sync:
// XChaCha20-Poly1305 data encryption, X25519 key envelopes for pairing, and
// content-addressed blob keys derived from the workspace key.
package e2ee

import (
	"bytes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"golang.org/x/crypto/chacha20poly1305"
)

const (
	// KeySize is the workspace key length in bytes.
	KeySize   = 32
	nonceSize = chacha20poly1305.NonceSizeX
	// maxEnvelopePayload bounds the key material an envelope may wrap.
	maxEnvelopePayload = 8 << 10
	// maxKeys bounds how many rotated keys a keyring keeps.
	maxKeys = 32
)

var magic = []byte("MLE1")

// GenerateKey returns a random 32-byte workspace key.
func GenerateKey() ([]byte, error) {
	key := make([]byte, KeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return key, nil
}

// EncodeKey encodes a key for storage in the OS keychain.
func EncodeKey(key []byte) string {
	return base64.RawURLEncoding.EncodeToString(key)
}

// DecodeKey decodes a key written by EncodeKey.
func DecodeKey(s string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	if len(raw) != KeySize {
		return nil, errors.New("e2ee: invalid key length")
	}
	return raw, nil
}

// GenerateKeypair creates an X25519 keypair encoded as base64url strings.
func GenerateKeypair() (private, public string, err error) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.RawURLEncoding.EncodeToString(key.Bytes()),
		base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), nil
}

func parsePrivate(s string) (*ecdh.PrivateKey, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	return ecdh.X25519().NewPrivateKey(raw)
}

func parsePublic(s string) (*ecdh.PublicKey, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	return ecdh.X25519().NewPublicKey(raw)
}

type envelope struct {
	Version    int    `json:"v"`
	Ephemeral  string `json:"epk"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ct"`
}

// SealEnvelope wraps key material (usually a serialized Keyring) for the
// recipient's X25519 public key using an ephemeral X25519 key, HKDF-SHA256 and
// XChaCha20-Poly1305.
func SealEnvelope(workspaceKey []byte, recipientPublic string) (string, error) {
	if len(workspaceKey) == 0 || len(workspaceKey) > maxEnvelopePayload {
		return "", errors.New("e2ee: invalid envelope payload")
	}
	recipient, err := parsePublic(recipientPublic)
	if err != nil {
		return "", fmt.Errorf("e2ee: invalid recipient key: %w", err)
	}
	ephemeral, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	shared, err := ephemeral.ECDH(recipient)
	if err != nil {
		return "", err
	}
	key, err := hkdf.Key(sha256.New, shared, nil, "mallowen-envelope-v1", KeySize)
	if err != nil {
		return "", err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, nonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := aead.Seal(nil, nonce, workspaceKey, nil)
	raw, err := json.Marshal(envelope{
		Version:    1,
		Ephemeral:  base64.RawURLEncoding.EncodeToString(ephemeral.PublicKey().Bytes()),
		Nonce:      base64.RawURLEncoding.EncodeToString(nonce),
		Ciphertext: base64.RawURLEncoding.EncodeToString(ct),
	})
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// OpenEnvelope unwraps a workspace key with the recipient's X25519 private key.
func OpenEnvelope(sealed, recipientPrivate string) ([]byte, error) {
	var env envelope
	if err := json.Unmarshal([]byte(sealed), &env); err != nil {
		return nil, fmt.Errorf("e2ee: invalid key envelope: %w", err)
	}
	if env.Version != 1 {
		return nil, fmt.Errorf("e2ee: unsupported key envelope version %d", env.Version)
	}
	priv, err := parsePrivate(recipientPrivate)
	if err != nil {
		return nil, fmt.Errorf("e2ee: invalid private key: %w", err)
	}
	epkRaw, err := base64.RawURLEncoding.DecodeString(env.Ephemeral)
	if err != nil {
		return nil, err
	}
	epk, err := ecdh.X25519().NewPublicKey(epkRaw)
	if err != nil {
		return nil, err
	}
	shared, err := priv.ECDH(epk)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, shared, nil, "mallowen-envelope-v1", KeySize)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	nonce, err := base64.RawURLEncoding.DecodeString(env.Nonce)
	if err != nil || len(nonce) != nonceSize {
		return nil, errors.New("e2ee: invalid envelope nonce")
	}
	ct, err := base64.RawURLEncoding.DecodeString(env.Ciphertext)
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, errors.New("e2ee: could not open key envelope")
	}
	if len(plain) == 0 || len(plain) > maxEnvelopePayload {
		return nil, errors.New("e2ee: invalid envelope payload")
	}
	return plain, nil
}

// Encrypt seals data as magic || nonce || ciphertext.
func Encrypt(key, plaintext []byte) ([]byte, error) {
	aead, err := newAEAD(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, nonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(magic)+len(nonce)+len(plaintext)+aead.Overhead())
	out = append(out, magic...)
	out = append(out, nonce...)
	out = aead.Seal(out, nonce, plaintext, nil)
	return out, nil
}

// IsEncrypted reports whether data starts with the encryption magic.
func IsEncrypted(data []byte) bool {
	return bytes.HasPrefix(data, magic)
}

// Decrypt opens data written by Encrypt.
func Decrypt(key, data []byte) ([]byte, error) {
	if !IsEncrypted(data) {
		return nil, errors.New("e2ee: data is not encrypted")
	}
	if len(data) < len(magic)+nonceSize {
		return nil, errors.New("e2ee: truncated ciphertext")
	}
	aead, err := newAEAD(key)
	if err != nil {
		return nil, err
	}
	nonce := data[len(magic) : len(magic)+nonceSize]
	return aead.Open(nil, nonce, data[len(magic)+nonceSize:], nil)
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != KeySize {
		return nil, errors.New("e2ee: invalid key length")
	}
	return chacha20poly1305.NewX(key)
}

// BlobKey maps a plaintext content hash to the opaque key the relay stores
// the encrypted blob under.
func BlobKey(key []byte, plaintextSHA string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("mallowen-blob-v1:"))
	mac.Write([]byte(plaintextSHA))
	return hex.EncodeToString(mac.Sum(nil))
}

// Keyring is the workspace's symmetric key history. Keys[0] is the current
// key used for new ciphertext; older keys stay available to read data written
// before a rotation. The whole keyring is what a pairing envelope wraps, so a
// newly paired device can also read older data.
type Keyring struct {
	Version int      `json:"version"`
	Keys    []string `json:"keys"`
}

// NewKeyring starts a keyring at version with one key.
func NewKeyring(version int, key []byte) *Keyring {
	return &Keyring{Version: version, Keys: []string{EncodeKey(key)}}
}

func (k *Keyring) rawKeys() ([][]byte, error) {
	if k == nil || len(k.Keys) == 0 {
		return nil, errors.New("e2ee: empty keyring")
	}
	out := make([][]byte, 0, len(k.Keys))
	for _, encoded := range k.Keys {
		key, err := DecodeKey(encoded)
		if err != nil {
			return nil, err
		}
		out = append(out, key)
	}
	return out, nil
}

// Current returns the newest key, used for encrypting new data.
func (k *Keyring) Current() ([]byte, error) {
	if k == nil || len(k.Keys) == 0 {
		return nil, errors.New("e2ee: empty keyring")
	}
	return DecodeKey(k.Keys[0])
}

// Encrypt seals plaintext with the current key.
func (k *Keyring) Encrypt(plaintext []byte) ([]byte, error) {
	key, err := k.Current()
	if err != nil {
		return nil, err
	}
	return Encrypt(key, plaintext)
}

// Decrypt tries every key in the ring, newest first.
func (k *Keyring) Decrypt(data []byte) ([]byte, error) {
	keys, err := k.rawKeys()
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		if out, err := Decrypt(key, data); err == nil {
			return out, nil
		}
	}
	return nil, errors.New("e2ee: could not decrypt data")
}

// BlobKey maps a plaintext content hash to the relay path under the current
// key.
func (k *Keyring) BlobKey(plaintextSHA string) (string, error) {
	key, err := k.Current()
	if err != nil {
		return "", err
	}
	return BlobKey(key, plaintextSHA), nil
}

// BlobKeys maps a plaintext content hash under every key in the ring, newest
// first, so a download can find blobs uploaded before a rotation.
func (k *Keyring) BlobKeys(plaintextSHA string) ([]string, error) {
	keys, err := k.rawKeys()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, BlobKey(key, plaintextSHA))
	}
	return out, nil
}

// Rotate prepends a fresh key at the given version. Older keys stay in the
// ring so existing ciphertext remains readable.
func (k *Keyring) Rotate(version int) (*Keyring, error) {
	if k == nil || len(k.Keys) == 0 {
		return nil, errors.New("e2ee: empty keyring")
	}
	if version <= 0 {
		return nil, errors.New("e2ee: invalid keyring version")
	}
	key, err := GenerateKey()
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(k.Keys)+1)
	keys = append(keys, EncodeKey(key))
	keys = append(keys, k.Keys...)
	if len(keys) > maxKeys {
		keys = keys[:maxKeys]
	}
	return &Keyring{Version: version, Keys: keys}, nil
}

// VerifyRotation checks that k is a legitimate successor to prev: it is
// newer, it still contains prev's current key (proving the creator held the
// previous workspace key), and it uses a different current key. This stops a
// relay or another token holder from installing a keyring of their own.
func (k *Keyring) VerifyRotation(prev *Keyring) error {
	if err := k.validate(); err != nil {
		return err
	}
	if err := prev.validate(); err != nil {
		return err
	}
	if k.Version <= prev.Version {
		return fmt.Errorf("e2ee: keyring version %d is not newer than %d", k.Version, prev.Version)
	}
	oldKey, err := prev.Current()
	if err != nil {
		return err
	}
	continued := false
	for _, encoded := range k.Keys {
		key, err := DecodeKey(encoded)
		if err != nil {
			return err
		}
		if subtle.ConstantTimeCompare(key, oldKey) == 1 {
			continued = true
			break
		}
	}
	if !continued {
		return errors.New("e2ee: keyring does not continue the previous key")
	}
	newKey, err := k.Current()
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(newKey, oldKey) == 1 {
		return errors.New("e2ee: keyring rotation did not change the current key")
	}
	return nil
}

// String encodes the keyring for keychain storage.
func (k *Keyring) String() string {
	raw, _ := json.Marshal(k)
	return string(raw)
}

func (k *Keyring) validate() error {
	if k == nil {
		return errors.New("e2ee: empty keyring")
	}
	if k.Version <= 0 {
		return errors.New("e2ee: invalid keyring version")
	}
	if len(k.Keys) == 0 || len(k.Keys) > maxKeys {
		return errors.New("e2ee: invalid keyring keys")
	}
	for _, encoded := range k.Keys {
		if _, err := DecodeKey(encoded); err != nil {
			return err
		}
	}
	return nil
}

// ParseKeyring decodes a keyring written by String.
func ParseKeyring(s string) (*Keyring, error) {
	var k Keyring
	if err := json.Unmarshal([]byte(s), &k); err != nil {
		return nil, fmt.Errorf("e2ee: invalid keyring: %w", err)
	}
	if err := k.validate(); err != nil {
		return nil, err
	}
	return &k, nil
}

// Seal wraps the whole keyring for a device's X25519 public key.
func (k *Keyring) Seal(recipientPublic string) (string, error) {
	if err := k.validate(); err != nil {
		return "", err
	}
	raw, err := json.Marshal(k)
	if err != nil {
		return "", err
	}
	return SealEnvelope(raw, recipientPublic)
}

// OpenKeyring unwraps a sealed keyring with the device's X25519 private key.
func OpenKeyring(sealed, recipientPrivate string) (*Keyring, error) {
	raw, err := OpenEnvelope(sealed, recipientPrivate)
	if err != nil {
		return nil, err
	}
	var k Keyring
	if err := json.Unmarshal(raw, &k); err != nil {
		return nil, fmt.Errorf("e2ee: invalid keyring: %w", err)
	}
	if err := k.validate(); err != nil {
		return nil, err
	}
	return &k, nil
}
