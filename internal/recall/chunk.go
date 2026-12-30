package recall

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	chunkMax = 1500 // chars of one chunk; a char is one code point
	chunkMin = 20
)

// Chunks cuts text by LLD B.6 (chunk_text of the contract).
func Chunks(text string) (out []string) {
	keep := func(chunk string) {
		if utf8.RuneCountInString(chunk) >= chunkMin {
			out = append(out, chunk)
		}
	}
	if text = strings.TrimFunc(text, isSpace); utf8.RuneCountInString(text) <= chunkMax {
		keep(text)
		return out
	}
	open := ""
	for _, para := range paragraphs(text) {
		pieces := []string{para}
		if utf8.RuneCountInString(para) > chunkMax {
			pieces = sentences(para)
		}
		for _, sentence := range pieces {
			for runes := []rune(sentence); len(runes) > 0; {
				n := min(len(runes), chunkMax)
				piece := string(runes[:n])
				runes = runes[n:]
				switch {
				case open == "":
					open = piece
				case utf8.RuneCountInString(open)+2+n <= chunkMax:
					open += "\n\n" + piece
				default:
					keep(open)
					open = piece
				}
			}
		}
	}
	keep(open)
	return out
}

// isSpace is white space as the reference has it: also U+001C to U+001F.
func isSpace(r rune) bool { return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f }

// paragraphs splits at the blank lines and trims each part.
func paragraphs(text string) (out []string) {
	var lines []string
	for _, line := range append(strings.Split(text, "\n"), "") {
		if strings.TrimFunc(line, isSpace) != "" {
			lines = append(lines, line)
		} else if lines != nil {
			out = append(out, strings.TrimFunc(strings.Join(lines, "\n"), isSpace))
			lines = nil
		}
	}
	return out
}

// sentences splits at the white space that follows '.', '!' or '?'.
func sentences(para string) (out []string) {
	start, prev := 0, rune(0)
	for i, r := range para {
		if isSpace(r) && strings.ContainsRune(".!?", prev) {
			out = append(out, para[start:i])
			start = len(para) - len(strings.TrimLeftFunc(para[i:], isSpace))
		}
		prev = r
	}
	return append(out, para[start:])
}
