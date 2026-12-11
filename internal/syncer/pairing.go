package syncer

import (
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
)

// SAS derives the six-digit short authentication string both devices show.
// It runs HKDF-SHA256 over the code and both public keys in a stable order,
// so a relay that swapped a key would produce different numbers.
func SAS(code, initiatorKey, claimerKey string) string {
	keys := []string{initiatorKey, claimerKey}
	sort.Strings(keys)
	ikm := strings.ToUpper(strings.TrimSpace(code)) + "|" + keys[0] + "|" + keys[1]
	raw, err := hkdf.Key(sha256.New, []byte(ikm), nil, "mallowen-pairing-sas", 4)
	if err != nil {
		return "000000"
	}
	n := binary.BigEndian.Uint32(raw) % 1000000
	return fmt.Sprintf("%06d", n)
}
