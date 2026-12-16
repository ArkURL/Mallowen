package syncer

import (
	"encoding/base64"
	"encoding/json"
	"errors"

	"github.com/arkurl/Mallowen/internal/e2ee"
)

// sealedOpValue wraps an encrypted field value in a JSON object. Field
// values are JSON scalars, arrays or strings, never an object with this
// exact shape, so decryption is unambiguous.
type sealedOpValue struct {
	E2EE string `json:"e2ee"`
}

func encryptOpValue(ring *e2ee.Keyring, plain string) (string, error) {
	sealed, err := ring.Encrypt([]byte(plain))
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(sealedOpValue{E2EE: base64.RawURLEncoding.EncodeToString(sealed)})
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func decryptOpValue(ring *e2ee.Keyring, wire string) (string, error) {
	var wrapper sealedOpValue
	if err := json.Unmarshal([]byte(wire), &wrapper); err != nil || wrapper.E2EE == "" {
		return "", errors.New("sync: plaintext op value rejected")
	}
	raw, err := base64.RawURLEncoding.DecodeString(wrapper.E2EE)
	if err != nil {
		return "", err
	}
	plain, err := ring.Decrypt(raw)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
