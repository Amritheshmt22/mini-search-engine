// Package server exposes the index over HTTP.
package server

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Amritheshmt22/mini-search-engine/internal/index"
)

// Server holds the index and the optional snapshot path.
type Server struct {
	Index    *index.Index
	Log      *log.Logger
	DataPath string // where /admin/snapshot writes; empty means no persistence
}

// New builds a server.
func New(ix *index.Index, logger *log.Logger, dataPath string) *Server {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	return &Server{Index: ix, Log: logger, DataPath: dataPath}
}

// Handler returns the router.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /stats", s.handleStats)
	mux.HandleFunc("POST /documents", s.handleAdd)
	mux.HandleFunc("POST /documents/batch", s.handleAddBatch)
	mux.HandleFunc("GET /documents/{id}", s.handleGet)
	mux.HandleFunc("GET /search", s.handleSearch)
	mux.HandleFunc("POST /admin/snapshot", s.handleSnapshot)
	return s.withLogging(mux)
}

func (s *Server) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &recorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.Log.Printf("%s %s%s -> %d (%s)", r.Method, r.URL.Path, queryString(r), rec.status, time.Since(start).Round(time.Microsecond))
	})
}

func queryString(r *http.Request) string {
	if r.URL.RawQuery == "" {
		return ""
	}
	return "?" + r.URL.RawQuery
}

type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	if v == nil {
		return
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
}

func writeError(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "documents": s.Index.Len()})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Index.Stats())
}

type addRequest struct {
	ID   *uint64 `json:"id"`
	Text string  `json:"text"`
}

func (s *Server) handleAdd(w http.ResponseWriter, r *http.Request) {
	var req addRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(req.Text) == "" {
		writeError(w, http.StatusBadRequest, errors.New("text is required"))
		return
	}
	if req.ID != nil {
		if err := s.Index.AddWithID(*req.ID, req.Text); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"id": *req.ID, "documents": s.Index.Len()})
		return
	}
	id := s.Index.Add(req.Text)
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "documents": s.Index.Len()})
}

type batchRequest struct {
	Documents []addRequest `json:"documents"`
}

func (s *Server) handleAddBatch(w http.ResponseWriter, r *http.Request) {
	var req batchRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if len(req.Documents) == 0 {
		writeError(w, http.StatusBadRequest, errors.New("documents is required"))
		return
	}
	added := 0
	for _, d := range req.Documents {
		if strings.TrimSpace(d.Text) == "" {
			continue
		}
		if d.ID != nil {
			s.Index.AddWithID(*d.ID, d.Text)
		} else {
			s.Index.Add(d.Text)
		}
		added++
	}
	writeJSON(w, http.StatusOK, map[string]any{"added": added, "documents": s.Index.Len()})
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("id must be an unsigned integer"))
		return
	}
	doc, ok := s.Index.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("no such document"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": doc.ID, "text": doc.Text, "words": doc.Len})
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if strings.TrimSpace(q) == "" {
		writeError(w, http.StatusBadRequest, errors.New("q is required"))
		return
	}
	k := 10
	if raw := r.URL.Query().Get("k"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, errors.New("k must be a positive integer"))
			return
		}
		k = parsed
	}
	if k > 100 {
		writeError(w, http.StatusBadRequest, errors.New("k must be 100 or less"))
		return
	}

	start := time.Now()
	results, err := s.Index.Search(q, k)
	took := time.Since(start)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	echoed := q
	if parsed, perr := index.Parse(q); perr == nil {
		echoed = parsed.String()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"query":      echoed,
		"count":      len(results),
		"results":    results,
		"took_micro": took.Microseconds(),
	})
}

func (s *Server) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	if s.DataPath == "" {
		writeError(w, http.StatusBadRequest, errors.New("no data path configured"))
		return
	}
	tmp := s.DataPath + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.Index.Save(f); err != nil {
		f.Close()
		os.Remove(tmp)
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	// Rename last: a crash mid-write leaves the previous snapshot intact.
	if err := os.Rename(tmp, s.DataPath); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	size := int64(0)
	if info, statErr := os.Stat(s.DataPath); statErr == nil {
		size = info.Size()
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": s.DataPath, "bytes": size, "documents": s.Index.Len()})
}

func decodeBody(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 16<<20))
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("empty request body")
		}
		return err
	}
	return nil
}
