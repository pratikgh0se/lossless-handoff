package cli

import (
	"io/fs"
	"syscall"
	"time"
)

// birthTime is when a file was made (9.7 rule 1); zero is not known.
func birthTime(info fs.FileInfo) time.Time {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(stat.Birthtimespec.Unix())
	}
	return time.Time{}
}
