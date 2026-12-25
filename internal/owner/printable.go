package owner

import (
	"strings"
	"unicode"
)

// unprinted are the characters that pa recall and pa open print as a blank (the
// print rule of LLD 9.2; contract R13): the control characters (C0, DEL, C1),
// the line and paragraph separators, the bidi marks and the invisible characters.
var unprinted = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x0000, Hi: 0x001f, Stride: 1}, {Lo: 0x007f, Hi: 0x009f, Stride: 1}, {Lo: 0x00ad, Hi: 0x00ad, Stride: 1},
		{Lo: 0x061c, Hi: 0x061c, Stride: 1}, {Lo: 0x200b, Hi: 0x200f, Stride: 1}, {Lo: 0x2028, Hi: 0x202e, Stride: 1},
		{Lo: 0x2060, Hi: 0x2060, Stride: 1}, {Lo: 0x2066, Hi: 0x2069, Stride: 1}, {Lo: 0xfeff, Hi: 0xfeff, Stride: 1},
	},
	R32: []unicode.Range32{{Lo: 0xe0000, Hi: 0xe007f, Stride: 1}},
}

// Printable gives stored text by the print rule. With lines, newline and tab stay.
func Printable(s string, lines bool) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unprinted, r) && !(lines && (r == '\n' || r == '\t')) {
			return ' '
		}
		return r
	}, s)
}
