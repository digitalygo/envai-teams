// Package run implements the in-memory run session manager of the execution
// plane: one Session per Agent Team Protocol run, with a replayable event
// buffer, subscriber fan-out, SSE streaming and a TTL-based lifecycle. It
// imports orchestrator only.
package run

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync/atomic"
	"time"
)

// runIDPrefix prefixes session ids: run_<ulid>.
const runIDPrefix = "run_"

// crockfordAlphabet is the Crockford base32 alphabet used by ULIDs: it omits
// I, L, O and U so identifiers stay unambiguous in human-readable form.
// Mirrored from internal/orchestrator to keep this package import-light.
const crockfordAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// lastULIDMS tracks the most recent millisecond timestamp handed out so ULID
// prefixes stay non-decreasing even when the wall clock jumps backwards or
// stays still: repeated calls within the same millisecond advance past the
// previous timestamp.
var lastULIDMS atomic.Int64

// ulidTimeMS returns a non-decreasing Unix-milliseconds timestamp for one
// ULID: the current wall-clock ms when it has moved forward, otherwise the
// previous timestamp plus one.
func ulidTimeMS() int64 {
	now := time.Now().UnixMilli()
	for {
		prev := lastULIDMS.Load()
		ms := now
		if prev >= now {
			ms = prev + 1
		}
		if lastULIDMS.CompareAndSwap(prev, ms) {
			return ms
		}
	}
}

// newULID returns a 26-character Crockford base32 ULID: a 48-bit
// Unix-milliseconds timestamp (10 chars) followed by 80 bits of crypto/rand
// randomness (16 chars). On crypto/rand failure it falls back to the hex of
// the time in nanoseconds.
func newULID() string {
	var b [16]byte
	ms := uint64(ulidTimeMS())
	// Most significant 6 bytes: the 48-bit timestamp.
	b[0] = byte(ms >> 40)
	b[1] = byte(ms >> 32)
	b[2] = byte(ms >> 24)
	b[3] = byte(ms >> 16)
	b[4] = byte(ms >> 8)
	b[5] = byte(ms)
	if _, err := rand.Read(b[6:]); err != nil {
		return randomHexID()
	}
	// Encode the 128-bit value MSB-first in 26 groups of 5 bits; the final
	// group reads past bit 127 and pads with zeroes.
	var out [26]byte
	bit := 0
	for i := 0; i < 26; i++ {
		var v byte
		for j := 0; j < 5; j++ {
			v <<= 1
			if readULIDBit(b, bit) {
				v |= 1
			}
			bit++
		}
		out[i] = crockfordAlphabet[v]
	}
	return string(out[:])
}

// readULIDBit reports the bit at position pos of a 128-bit value, where 0 is
// the most significant bit; positions beyond bit 127 read as zero.
func readULIDBit(b [16]byte, pos int) bool {
	if pos >= 128 {
		return false
	}
	return b[pos/8]&(1<<(7-pos%8)) != 0
}

// randomHexID is the fallback id generator: the hex encoding of the current
// time in nanoseconds.
func randomHexID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(fmt.Sprintf("%d", time.Now().UnixNano())))
	}
	return hex.EncodeToString(b)
}

// newRunID returns a fresh session id: run_ followed by a 26-char Crockford
// ULID.
func newRunID() string {
	return runIDPrefix + newULID()
}
