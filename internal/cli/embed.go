package cli

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
)

const (
	vecDims      = 1024
	embedTimeout = 2 * time.Second // 4.4
	embedLimit   = 1 << 20         // bytes of an answer for each input
)

var (
	errEmbedRemote = errors.New("embed: the address is not loopback")
	errEmbedAnswer = errors.New("embed: bad answer")
)

// The transport has no proxy, and the address rule (9.4) is in its dial. A call
// uses the transport only: a redirect would send the text to another server, and
// a transport follows none.
var (
	embedClient = &http.Client{Transport: &http.Transport{DialContext: dialLoopback}}
	// The connect itself checks the IP address, so no lookup comes between.
	embedConnect = (&net.Dialer{Control: loopbackIP}).DialContext
)

// loopbackHost is true for localhost, 127.0.0.0/8 and ::1. No name is resolved.
func loopbackHost(host string) bool {
	if strings.ToLower(host) == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && (ip == netip.IPv6Loopback() || ip.Is4() && ip.IsLoopback())
}

// asciiHost is false for an empty host and for one with other letters: net/http
// would change those before the dial, for example a full-width l to l.
func asciiHost(host string) bool {
	return host != "" && !strings.ContainsFunc(host, func(r rune) bool { return r > unicode.MaxASCII })
}

func dialLoopback(ctx context.Context, network, address string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil || !loopbackHost(host) {
		return nil, errEmbedRemote
	}
	return embedConnect(ctx, network, address)
}

func loopbackIP(_, address string, _ syscall.RawConn) error {
	if addr, err := netip.ParseAddrPort(address); err != nil || !addr.Addr().Unmap().IsLoopback() {
		return errEmbedRemote
	}
	return nil
}

func embedReason(err error) string {
	var timeout interface{ Timeout() bool }
	switch {
	case errors.Is(err, errEmbedRemote):
		return "embed_remote_refused"
	case errors.As(err, &timeout) && timeout.Timeout():
		return "embed_timeout"
	case errors.Is(err, errEmbedAnswer):
		return "embed_bad_answer"
	}
	return "embed_unreachable"
}

func (a *app) embedModel() string { return cmp.Or(os.Getenv("PA_EMBED_MODEL"), "bge-m3") }

// embed gives the unit vector of the masked text (J.4), or nil when the meaning
// part is off or fails.
func (a *app) embed(text, chain string) []float32 {
	on, err := config.MeaningSearch(a.home)
	if err == nil && !on {
		return nil
	}
	if err != nil { // the config cannot be read: no call is made
		a.logEvent("embed_fail", map[string]any{"chain": chain})
		return nil
	}
	vec, err := a.requestVec(owner.Mask(text))
	if err != nil {
		a.logEvent("embed_fail", map[string]any{"chain": chain, "reason": embedReason(err)})
		return nil
	}
	return vec
}

func (a *app) requestVec(text string) ([]float32, error) {
	vecs, err := a.requestVecs([]string{text}, embedTimeout)
	if err != nil {
		return nil, err
	}
	return vecs[0], nil
}

// requestVecs makes one call and gives one unit vector for each text, in order.
func (a *app) requestVecs(texts []string, timeout time.Duration) ([][]float32, error) {
	body, err := json.Marshal(map[string]any{"model": a.embedModel(), "input": texts, "keep_alive": "30m"})
	if err != nil {
		return nil, err
	}
	url := strings.TrimRight(cmp.Or(os.Getenv("PA_EMBED_URL"), "http://localhost:11434"), "/")
	ctx, cancel := context.WithTimeout(context.Background(), a.seam("PA_EMBED_TIMEOUT_S", timeout))
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/api/embed", bytes.NewReader(body))
	// These fail before the dial, and none names a loopback address.
	if err != nil || !asciiHost(req.URL.Hostname()) || req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return nil, errEmbedRemote
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := embedClient.Transport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %s", errEmbedAnswer, resp.Status)
	}
	var out struct {
		Embeddings [][]*float32 `json:"embeddings"` // a null is not a number
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, int64(len(texts))*embedLimit)).Decode(&out); err != nil {
		return nil, fmt.Errorf("%w: %w", errEmbedAnswer, err)
	}
	if len(out.Embeddings) != len(texts) {
		return nil, fmt.Errorf("%w: not one vector for each input", errEmbedAnswer)
	}
	vecs := make([][]float32, len(texts))
	for i, numbers := range out.Embeddings {
		if vecs[i], err = unitVec(numbers); err != nil {
			return nil, err
		}
	}
	return vecs, nil
}

// unitVec scales the numbers of an answer to a vector of length 1.
func unitVec(numbers []*float32) ([]float32, error) {
	if len(numbers) != vecDims || slices.Contains(numbers, nil) {
		return nil, fmt.Errorf("%w: not a vector of 1024", errEmbedAnswer)
	}
	vec := make([]float32, vecDims)
	for i, number := range numbers {
		vec[i] = *number
	}
	length := math.Sqrt(dot(vec, vec))
	if length == 0 || math.IsInf(length, 0) {
		return nil, fmt.Errorf("%w: the vector has no direction", errEmbedAnswer)
	}
	for i := range vec {
		vec[i] = float32(float64(vec[i]) / length)
	}
	return vec, nil
}

func dot(a, b []float32) (sum float64) {
	for i := range a {
		sum += float64(a[i]) * float64(b[i])
	}
	return sum
}

// cosine of two unit vectors; 0 when one is missing.
func cosine(a, b []float32) float64 {
	if len(a) != len(b) {
		return 0
	}
	return dot(a, b)
}

func encodeVec(vec []float32) []byte {
	out := make([]byte, 0, 4*len(vec))
	for _, v := range vec {
		out = binary.LittleEndian.AppendUint32(out, math.Float32bits(v))
	}
	return out
}

func decodeVec(data []byte) []float32 {
	if len(data) != 4*vecDims {
		return nil
	}
	vec := make([]float32, vecDims)
	for i := range vec {
		vec[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[4*i:]))
	}
	return vec
}
