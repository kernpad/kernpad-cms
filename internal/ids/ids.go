// Package ids provides ULID generation.
package ids

import (
	"crypto/rand"
	"time"

	"github.com/oklog/ulid/v2"
)

var entropy = ulid.Monotonic(rand.Reader, 0)

// New returns a new 26-character ULID.
func New() string {
	return ulid.MustNew(ulid.Timestamp(time.Now()), entropy).String()
}
