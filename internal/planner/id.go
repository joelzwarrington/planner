package planner

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"fmt"

	"github.com/sqids/sqids-go"
)

var ids = func() *sqids.Sqids {
	s, err := sqids.New()
	if err != nil {
		panic(err) // the default options are valid
	}
	return s
}()

// NewID returns a random ID, which is up to 12 characters long. It's not a secret.
func NewID() string {
	var b [8]byte
	rand.Read(b[:]) // never fails
	return encodeID(b[:])
}

// newID returns an ID made from text that isn't taken. The same text gets the
// same ID, so that copies of a file can be synced without duplicating its items.
func newID(text string, taken func(id string) bool) string {
	for n := 0; ; n++ {
		sum := sha256.Sum256(fmt.Appendf(nil, "%s\n%d", text, n))
		if id := encodeID(sum[:]); !taken(id) {
			return id
		}
	}
}

// encodeID returns an ID for the first 8 bytes of b.
func encodeID(b []byte) string {
	id, err := ids.Encode([]uint64{binary.BigEndian.Uint64(b)})
	if err != nil {
		panic(err) // only if every way to write the number has a blocked word
	}
	return id
}
