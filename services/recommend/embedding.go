package recommend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

func dir(path string) string { return filepath.Dir(path) }

type Embedder struct {
	BaseURL, Model string
	Client         *http.Client
}

func (e Embedder) Embed(ctx context.Context, texts []string) ([]Vector, error) {
	u, err := url.Parse(e.BaseURL)
	if err != nil || u.Scheme != "http" || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" && u.Hostname() != "::1") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("embedding URL must be HTTP on loopback")
	}
	data, _ := json.Marshal(map[string]any{"model": e.Model, "input": texts, "encoding_format": "float"})
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(e.BaseURL, "/")+"/embeddings", bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 2 * time.Minute}
	if e.Client != nil {
		copy := *e.Client
		client = &copy
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("local embedding server unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("embedding request failed (response suppressed)")
	}
	var result struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&result); err != nil {
		return nil, errors.New("invalid embedding response")
	}
	if len(result.Data) != len(texts) {
		return nil, errors.New("embedding count mismatch")
	}
	out := make([]Vector, len(texts))
	seen := map[int]bool{}
	dim := 0
	for _, v := range result.Data {
		if v.Index < 0 || v.Index >= len(out) || seen[v.Index] {
			return nil, errors.New("invalid embedding index")
		}
		seen[v.Index] = true
		if dim == 0 {
			dim = len(v.Embedding)
		}
		if len(v.Embedding) != dim || dim == 0 {
			return nil, errors.New("embedding dimension mismatch")
		}
		out[v.Index] = Vector{Dense: v.Embedding}
		if !Normalize(&out[v.Index]) {
			return nil, errors.New("invalid embedding vector")
		}
	}
	return out, nil
}
func BuildDense(ctx context.Context, cat Catalog, e Embedder, revision string, batch int, progress func(int, int)) (*Index, error) {
	if batch < 1 || batch > 32 {
		return nil, errors.New("batch size must be 1..32")
	}
	if revision == "" {
		return nil, errors.New("set model revision/checksum for index provenance")
	}
	b, _ := json.Marshal(cat)
	idx := &Index{Version: 1, Provider: "embedding", Model: e.Model, Revision: revision, CatalogHash: fingerprint(string(b))}
	dim := 0
	for start := 0; start < len(cat.Courses); start += batch {
		end := start + batch
		if end > len(cat.Courses) {
			end = len(cat.Courses)
		}
		texts := []string{}
		for _, c := range cat.Courses[start:end] {
			texts = append(texts, Document(c))
		}
		vecs, err := e.Embed(ctx, texts)
		if err != nil {
			return nil, err
		}
		for j, v := range vecs {
			if dim == 0 {
				dim = len(v.Dense)
			}
			if dim != len(v.Dense) {
				return nil, errors.New("model dimensions changed during build")
			}
			idx.Entries = append(idx.Entries, Entry{cat.Courses[start+j], v})
		}
		if progress != nil {
			progress(end, len(cat.Courses))
		}
	}
	return idx, nil
}
