package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
)

// omap is a JSON object that keeps the order of its keys.
type omap struct {
	keys []string
	vals map[string]any
}

func newOmap() *omap { return &omap{vals: map[string]any{}} }

func (m *omap) get(k string) (any, bool) { v, ok := m.vals[k]; return v, ok }

func (m *omap) set(k string, v any) {
	if _, ok := m.vals[k]; !ok {
		m.keys = append(m.keys, k)
	}
	m.vals[k] = v
}

// parseOrdered reads one JSON value; objects are *omap, numbers json.Number.
func parseOrdered(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := readOrdered(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing data")
	}
	return v, nil
}

func readOrdered(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return tok, nil
	}
	if delim == '{' {
		m := newOmap()
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			v, err := readOrdered(dec)
			if err != nil {
				return nil, err
			}
			m.set(key.(string), v)
		}
		_, err := dec.Token()
		return m, err
	}
	arr := []any{}
	for dec.More() {
		v, err := readOrdered(dec)
		if err != nil {
			return nil, err
		}
		arr = append(arr, v)
	}
	_, err = dec.Token()
	return arr, err
}

// canonical is the form of P20 step 3: Python json.dumps(indent=2,
// ensure_ascii=False) and one newline.
func canonical(v any) string {
	var sb strings.Builder
	writeCanonical(&sb, v, "")
	sb.WriteByte('\n')
	return sb.String()
}

func quote(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(s)
	out := strings.TrimSuffix(buf.String(), "\n")
	return strings.NewReplacer(`\u2028`, "\u2028", `\u2029`, "\u2029").Replace(out)
}

func writeCanonical(sb *strings.Builder, v any, indent string) {
	inner := indent + "  "
	switch t := v.(type) {
	case *omap:
		if len(t.keys) == 0 {
			sb.WriteString("{}")
			return
		}
		sb.WriteString("{\n")
		for i, k := range t.keys {
			sb.WriteString(inner + quote(k) + ": ")
			writeCanonical(sb, t.vals[k], inner)
			sb.WriteString(map[bool]string{true: "\n", false: ",\n"}[i == len(t.keys)-1])
		}
		sb.WriteString(indent + "}")
	case []any:
		if len(t) == 0 {
			sb.WriteString("[]")
			return
		}
		sb.WriteString("[\n")
		for i, e := range t {
			sb.WriteString(inner)
			writeCanonical(sb, e, inner)
			sb.WriteString(map[bool]string{true: "\n", false: ",\n"}[i == len(t)-1])
		}
		sb.WriteString(indent + "]")
	case string:
		sb.WriteString(quote(t))
	case json.Number:
		sb.WriteString(string(t))
	case bool:
		sb.WriteString(map[bool]string{true: "true", false: "false"}[t])
	default:
		sb.WriteString("null")
	}
}

// unifiedDiff is a unified diff with 3 context lines, or "" for equal texts.
func unifiedDiff(oldText, newText, oldName, newName string) string {
	if oldText == newText {
		return ""
	}
	a, b := splitLines(oldText), splitLines(newText)
	// lcs[i][j] = length of the common tail of a[i:] and b[j:]
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	type op struct {
		sign byte
		text string
	}
	var ops []op
	for i, j := 0, 0; i < len(a) || j < len(b); {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			ops = append(ops, op{' ', a[i]})
			i, j = i+1, j+1
		case j < len(b) && (i == len(a) || lcs[i][j+1] >= lcs[i+1][j]):
			ops = append(ops, op{'+', b[j]})
			j++
		default:
			ops = append(ops, op{'-', a[i]})
			i++
		}
	}

	const ctx = 3
	var sb strings.Builder
	sb.WriteString("--- " + oldName + "\n+++ " + newName + "\n")
	oldAt, newAt := 1, 1 // line numbers of ops[k]
	for k := 0; k < len(ops); {
		if ops[k].sign == ' ' {
			k, oldAt, newAt = k+1, oldAt+1, newAt+1
			continue
		}
		// A hunk: from ctx lines before the change to ctx lines after the last
		// change that is within 2*ctx lines of the next.
		start := max(0, k-ctx)
		lead := k - start
		end, quiet := k, 0
		for end < len(ops) && quiet <= 2*ctx {
			if ops[end].sign == ' ' {
				quiet++
			} else {
				quiet = 0
			}
			end++
		}
		end -= quiet
		end = min(len(ops), end+ctx)
		var body strings.Builder
		oldN, newN := 0, 0
		for _, o := range ops[start:end] {
			body.WriteString(string(o.sign) + o.text + "\n")
			if o.sign != '+' {
				oldN++
			}
			if o.sign != '-' {
				newN++
			}
		}
		hunk := func(at, n int) string {
			if n == 0 {
				at--
			}
			return strconv.Itoa(at) + "," + strconv.Itoa(n)
		}
		sb.WriteString("@@ -" + hunk(oldAt-lead, oldN) + " +" + hunk(newAt-lead, newN) + " @@\n" + body.String())
		for ; k < end; k++ {
			if ops[k].sign != '+' {
				oldAt++
			}
			if ops[k].sign != '-' {
				newAt++
			}
		}
	}
	return sb.String()
}

func splitLines(s string) []string {
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}
