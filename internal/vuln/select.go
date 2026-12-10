package vuln

import (
	"context"

	"github.com/fabenejr/deplens/internal/cache"
)

// Select returns the source for a -vuln-source value: nil for "off", and for
// "auto" Snyk when its CLI is installed and signed in, OSV.dev otherwise.
func Select(ctx context.Context, choice string, c *cache.Dir, userAgent string) Source {
	switch choice {
	case "off":
		return nil
	case "snyk":
		return NewSnyk()
	case "auto":
		if s := NewSnyk(); s.Available(ctx) {
			return s
		}
	}
	return NewOSV(c, userAgent)
}
