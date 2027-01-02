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
	// An escaped backslash is taken first, so that the text \u2028 stays a text.
	return strings.NewReplacer(`\\`, `\\`, `\u2028`, "\u2028", `\u2029`, "\u2029").Replace(out)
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

// diffOp is one line of a diff: ' ' kept, '+' added, '-' removed.
type diffOp struct {
	sign byte
	text string
}

// lcsTable: lcs[i][j] = length of the common tail of a[i:] and b[j:]
func lcsTable(a, b []string) [][]int {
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
	return lcs
}

// diffOps walks the LCS table into one op per line.
func diffOps(a, b []string) []diffOp {
	lcs := lcsTable(a, b)
	var ops []diffOp
	for i, j := 0, 0; i < len(a) || j < len(b); {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			ops = append(ops, diffOp{' ', a[i]})
			i, j = i+1, j+1
		case j < len(b) && (i == len(a) || lcs[i][j+1] >= lcs[i+1][j]):
			ops = append(ops, diffOp{'+', b[j]})
			j++
		default:
			ops = append(ops, diffOp{'-', a[i]})
			i++
		}
	}
	return ops
}

// hunkEnd is the end of the hunk that starts at the change ops[k]: ctx lines
// after the last change that is within 2*ctx lines of the next.
func hunkEnd(ops []diffOp, k, ctx int) int {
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
	return min(len(ops), end+ctx)
}

// opCounts is the number of old lines and of new lines in ops.
func opCounts(ops []diffOp) (oldN, newN int) {
	for _, o := range ops {
		if o.sign != '+' {
			oldN++
		}
		if o.sign != '-' {
			newN++
		}
	}
	return oldN, newN
}

func hunkRange(at, n int) string {
	if n == 0 {
		at--
	}
	return strconv.Itoa(at) + "," + strconv.Itoa(n)
}

// writeHunk prints ops[start:end]; oldAt and newAt are the line numbers of the first line.
func writeHunk(sb *strings.Builder, ops []diffOp, oldAt, newAt int) {
	var body strings.Builder
	for _, o := range ops {
		body.WriteString(string(o.sign) + o.text + "\n")
	}
	oldN, newN := opCounts(ops)
	sb.WriteString("@@ -" + hunkRange(oldAt, oldN) + " +" + hunkRange(newAt, newN) + " @@\n" + body.String())
}

// unifiedDiff is a unified diff with 3 context lines, or "" for equal texts.
func unifiedDiff(oldText, newText, oldName, newName string) string {
	if oldText == newText {
		return ""
	}
	ops := diffOps(splitLines(oldText), splitLines(newText))
	const ctx = 3
	var sb strings.Builder
	sb.WriteString("--- " + oldName + "\n+++ " + newName + "\n")
	oldAt, newAt := 1, 1 // line numbers of ops[k]
	for k := 0; k < len(ops); {
		if ops[k].sign == ' ' {
			k, oldAt, newAt = k+1, oldAt+1, newAt+1
			continue
		}
		start := max(0, k-ctx)
		end := hunkEnd(ops, k, ctx)
		writeHunk(&sb, ops[start:end], oldAt-(k-start), newAt-(k-start))
		oldN, newN := opCounts(ops[k:end])
		k, oldAt, newAt = end, oldAt+oldN, newAt+newN
	}
	return sb.String()
}

func splitLines(s string) []string {
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}
