package upgrade

import (
	"testing"
	"time"
)

// SetDownloadTimeout shortens the download limit for one test.
func SetDownloadTimeout(t *testing.T, limit time.Duration) {
	previous := downloadTimeout
	downloadTimeout = limit
	t.Cleanup(func() { downloadTimeout = previous })
}
