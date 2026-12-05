package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/WilliamsStudentsOnline/wso-gpu/services/recommend"
)

func encode(w io.Writer, v any) error {
	e := json.NewEncoder(w)
	e.SetIndent("", "  ")
	return e.Encode(v)
}
func build(args []string) error {
	f := flag.NewFlagSet("build", flag.ContinueOnError)
	input := f.String("catalog", ".cache/courses/catalog.json", "catalog snapshot")
	out := f.String("out", ".cache/courses/index-tfidf.json", "index destination")
	provider := f.String("provider", "tfidf", "tfidf or embedding")
	base := f.String("embedding-url", "http://127.0.0.1:8083/v1", "loopback embedding endpoint")
	model := f.String("model", "wso-embed", "embedding model alias")
	revision := f.String("revision", "", "embedding artifact checksum/version (required for dense index)")
	batch := f.Int("batch", 8, "embedding documents per request, 1..32")
	if err := f.Parse(args); err != nil {
		return err
	}
	cat, err := recommend.ReadCatalog(*input)
	if err != nil {
		return err
	}
	var idx *recommend.Index
	switch *provider {
	case "tfidf":
		idx, err = recommend.BuildLexical(cat)
	case "embedding":
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
		defer cancel()
		idx, err = recommend.BuildDense(ctx, cat, recommend.Embedder{BaseURL: *base, Model: *model}, *revision, *batch, func(n, total int) { fmt.Fprintf(os.Stderr, "Embedded %d/%d public course documents\n", n, total) })
	default:
		return errors.New("provider must be tfidf or embedding")
	}
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(*out), 0700); err != nil {
		return err
	}
	if err = recommend.Save(*out, idx); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Indexed %d canonical courses using %s\n", len(idx.Entries), idx.Provider)
	return nil
}
func query(args []string, serve bool) error {
	f := flag.NewFlagSet("recommend", flag.ContinueOnError)
	path := f.String("index", ".cache/courses/index-tfidf.json", "vector index")
	base := f.String("embedding-url", "http://127.0.0.1:8083/v1", "embedding endpoint for uncached input courses")
	listen := f.String("listen", "127.0.0.1:8093", "loopback API address")
	if err := f.Parse(args); err != nil {
		return err
	}
	idx, err := recommend.Load(*path)
	if err != nil {
		return err
	}
	embed := recommend.Embedder{BaseURL: *base, Model: idx.Model}
	if !serve {
		var q recommend.Query
		d := json.NewDecoder(io.LimitReader(os.Stdin, 2<<20))
		d.DisallowUnknownFields()
		if err = d.Decode(&q); err != nil {
			return errors.New("invalid recommendation request")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		result, err := idx.Recommend(ctx, q, embed)
		if err != nil {
			return err
		}
		return encode(os.Stdout, result)
	}
	host, _, err := net.SplitHostPort(*listen)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("API must listen on a loopback IP")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		encode(w, map[string]any{"service": "wso-courses", "provider": idx.Provider, "routes": []string{"GET /api/info", "GET /api/courses?q=...", "GET /api/map", "GET /api/neighbors/:crse_id", "POST /api/search", "POST /api/recommend"}})
	})
	var projection recommend.Projection
	var projectionErr error
	var projectionOnce sync.Once
	mux.HandleFunc("GET /api/map", func(w http.ResponseWriter, r *http.Request) {
		projectionOnce.Do(func() { projection, projectionErr = idx.Project() })
		if projectionErr != nil {
			http.Error(w, "projection failed", 500)
			return
		}
		encode(w, projection)
	})
	mux.HandleFunc("GET /api/neighbors/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		var course recommend.Course
		found := false
		for _, e := range idx.Entries {
			if e.Course.ID == id {
				course = e.Course
				found = true
				break
			}
		}
		if !found {
			http.Error(w, "unknown canonical course", 404)
			return
		}
		term := 0
		if s := r.URL.Query().Get("term"); s != "" {
			var err error
			term, err = strconv.Atoi(s)
			if err != nil {
				http.Error(w, "invalid term", 400)
				return
			}
		}
		q := recommend.Query{Taken: []recommend.Taken{{ID: id}}, Limit: 10, Term: term}
		result, err := idx.Recommend(r.Context(), q, embed)
		if err != nil {
			http.Error(w, "neighbor lookup failed", 400)
			return
		}
		encode(w, map[string]any{"course": course, "results": result.Results, "provider": idx.Provider})
	})
	mux.HandleFunc("GET /api/info", func(w http.ResponseWriter, r *http.Request) {
		set := map[int]bool{}
		for _, e := range idx.Entries {
			for _, t := range e.Course.Terms {
				set[t] = true
			}
		}
		terms := []int{}
		for t := range set {
			terms = append(terms, t)
		}
		sort.Sort(sort.Reverse(sort.IntSlice(terms)))
		encode(w, map[string]any{"provider": idx.Provider, "model": idx.Model, "revision": idx.Revision, "course_count": len(idx.Entries), "terms": terms})
	})
	mux.HandleFunc("GET /api/courses", func(w http.ResponseWriter, r *http.Request) { encode(w, idx.Search(r.URL.Query().Get("q"))) })
	mux.HandleFunc("POST /api/search", func(w http.ResponseWriter, r *http.Request) {
		var q recommend.SearchQuery
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		d.DisallowUnknownFields()
		if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid search request", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		result, err := idx.SemanticSearch(ctx, q, embed)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		encode(w, result)
	})
	mux.HandleFunc("POST /api/recommend", func(w http.ResponseWriter, r *http.Request) {
		var q recommend.Query
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
		d.DisallowUnknownFields()
		if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid recommendation request", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		result, err := idx.Recommend(ctx, q, embed)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		encode(w, result)
	})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Restrict the local API listener to same-origin clients.
		if r.Host != *listen {
			http.Error(w, "invalid host", 403)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+*listen {
			http.Error(w, "invalid origin", 403)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		mux.ServeHTTP(w, r)
	})
	srv := &http.Server{Addr: *listen, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 130 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(c)
	}()
	fmt.Fprintf(os.Stderr, "Course similarity API: http://%s (%s, %d courses)\n", *listen, idx.Provider, len(idx.Entries))
	err = srv.ListenAndServe()
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}
func search(args []string) error {
	f := flag.NewFlagSet("search", flag.ContinueOnError)
	path := f.String("index", ".cache/courses/index-qwen.json", "vector index")
	base := f.String("embedding-url", "http://127.0.0.1:8083/v1", "loopback embedding endpoint")
	text := f.String("query", "", "interest/vibe query; alternatively read full JSON request from stdin")
	limit := f.Int("limit", 10, "maximum results, 1..10")
	term := f.Int("term", 0, "offered STRM, 0 means all terms")
	if err := f.Parse(args); err != nil {
		return err
	}
	idx, err := recommend.Load(*path)
	if err != nil {
		return err
	}
	q := recommend.SearchQuery{Query: *text, Limit: *limit, Term: *term}
	if *text == "" {
		d := json.NewDecoder(io.LimitReader(os.Stdin, 64<<10))
		d.DisallowUnknownFields()
		if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF {
			return errors.New("invalid search request")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	r, err := idx.SemanticSearch(ctx, q, recommend.Embedder{BaseURL: *base, Model: idx.Model})
	if err != nil {
		return err
	}
	return encode(os.Stdout, r)
}
func metadata(args []string) error {
	f := flag.NewFlagSet("metadata", flag.ContinueOnError)
	catalog := f.String("catalog", ".cache/courses/catalog.json", "catalog with refreshed metadata")
	path := f.String("index", ".cache/courses/index-qwen.json", "index to update without re-embedding")
	if err := f.Parse(args); err != nil {
		return err
	}
	cat, err := recommend.ReadCatalog(*catalog)
	if err != nil {
		return err
	}
	idx, err := recommend.Load(*path)
	if err != nil {
		return err
	}
	if err = idx.RefreshMetadata(cat); err != nil {
		return err
	}
	if err = recommend.Save(*path, idx); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Refreshed %d catalog records; existing vectors preserved\n", len(idx.Entries))
	return nil
}
func main() {
	var err error
	if len(os.Args) < 2 {
		err = errors.New("usage: wso-courses build|serve|recommend|search|metadata [flags]")
	} else {
		switch strings.ToLower(os.Args[1]) {
		case "build":
			err = build(os.Args[2:])
		case "serve":
			err = query(os.Args[2:], true)
		case "recommend":
			err = query(os.Args[2:], false)
		case "search":
			err = search(os.Args[2:])
		case "metadata":
			err = metadata(os.Args[2:])
		default:
			err = errors.New("unknown command")
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
