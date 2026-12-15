package store

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

var quotes = strings.NewReplacer("’", "'", "‘", "'", "“", `"`, "”", `"`)

// Norm is norm(s) of the Terms table.
func Norm(s string) string {
	s = strings.Join(strings.Fields(quotes.Replace(strings.ToLower(s))), " ")
	return strings.TrimRight(s, ".,;:!? ")
}

// TextSHA is the text_sha of owner words: the hash of their normal form. The
// hook path and the spool check use this one definition.
func TextSHA(words string) string {
	sum := sha256.Sum256([]byte(Norm(words)))
	return hex.EncodeToString(sum[:])
}
