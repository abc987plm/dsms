package idgen

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

func ServerID() string {
	return "srv-" + randHex(16)
}

func RegisterID() string {
	return "reg-" + randHex(16)
}

func TaskID(id uint64) string {
	return fmt.Sprintf("t-%d", id)
}

func RandomID(prefix string) string {
	return prefix + "-" + randHex(12)
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
