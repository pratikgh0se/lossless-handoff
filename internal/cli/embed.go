package cli

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
)

const (
	vecDims      = 1024
	embedTimeout = 2 * time.Second // 4.4
	embedLimit   = 1 << 20         // bytes of an answer
)

// A redirect would send the text to another server, so none is followed.
var embedClient = &http.Client{
	Timeout:       embedTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (a *app) embedModel() string { return cmp.Or(os.Getenv("PA_EMBED_MODEL"), "bge-m3") }

// embed gives the unit vector of text (J.4), or nil when the meaning part is
// off or fails.
func (a *app) embed(text, chain string) []float32 {
	on, err := config.MeaningSearch(a.home)
	if err == nil && !on {
		return nil
	}
	var vec []float32
	if err == nil {
		vec, err = a.requestVec(text)
	}
	if err != nil {
		a.logEvent("embed_fail", map[string]any{"chain": chain})
		return nil
	}
	return vec
}

func (a *app) requestVec(text string) ([]float32, error) {
	body, err := json.Marshal(map[string]any{"model": a.embedModel(), "input": []string{text}})
	if err != nil {
		return nil, err
	}
	url := strings.TrimRight(cmp.Or(os.Getenv("PA_EMBED_URL"), "http://localhost:11434"), "/")
	resp, err := embedClient.Post(url+"/api/embed", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(resp.Status)
	}
	var out struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, embedLimit)).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.Embeddings) != 1 || len(out.Embeddings[0]) != vecDims {
		return nil, errors.New("embed: not one vector of 1024")
	}
	vec := out.Embeddings[0]
	length := math.Sqrt(dot(vec, vec))
	if length == 0 || math.IsInf(length, 0) {
		return nil, errors.New("embed: the vector has no direction")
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
