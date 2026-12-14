//go:build !darwin

package cli

import (
	"io/fs"
	"time"
)

// birthTime is not known here (9.7 rule 1).
func birthTime(fs.FileInfo) time.Time { return time.Time{} }
