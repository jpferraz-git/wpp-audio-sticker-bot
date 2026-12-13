package web

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

//go:embed static/index.html
var indexHTML []byte

// Server serves the embedded trim-and-claim Web UI and upload API using Go's stdlib net/http.
type Server struct {
	httpServer     *http.Server
	store          *TokenStore
	botPhone       string
	maxVideoBytes  int64
	maxDurationSec int
	logger         *slog.Logger
}

// NewServer builds the HTTP server with Go 1.22+ method-aware routing and upload size protection.
func NewServer(
	addr string,
	botPhone string,
	maxVideoMB int,
	maxDurationSec int,
	store *TokenStore,
	logger *slog.Logger,
) *Server {
	s := &Server{
		store:          store,
		botPhone:       strings.TrimSpace(botPhone),
		maxVideoBytes:  int64(maxVideoMB) * 1024 * 1024,
		maxDurationSec: maxDurationSec,
		logger:         logger,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.handleIndex)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("POST /api/upload", s.handleUpload)

	s.httpServer = &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return s
}

// Handler exposes the internal mux for httptest unit tests.
func (s *Server) Handler() http.Handler {
	return s.httpServer.Handler
}

// Start runs the HTTP server in a background goroutine and shuts down cleanly when ctx is canceled.
func (s *Server) Start(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		s.logger.Info("web ui listening", "addr", s.httpServer.Addr)
		if err := s.httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("web server failed: %w", err)
	case <-time.After(50 * time.Millisecond):
		return nil
	}
}

// Shutdown gracefully drains active HTTP requests.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(indexHTML)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	// Cap total request body BEFORE reading to protect server RAM against oversized uploads.
	const multipartOverhead = 1 << 20 // 1 MiB for form fields/headers
	r.Body = http.MaxBytesReader(w, r.Body, s.maxVideoBytes+multipartOverhead)

	if err := r.ParseMultipartForm(4 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{
				"error": fmt.Sprintf("video exceeds max limit of %d MB", s.maxVideoBytes/(1024*1024)),
			})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid multipart upload"})
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	startSec, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue("start_sec")), 64)
	if err != nil || startSec < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid start_sec"})
		return
	}
	endSec, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue("end_sec")), 64)
	if err != nil || endSec <= startSec {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "end_sec must be greater than start_sec"})
		return
	}
	durSec := endSec - startSec
	if durSec > float64(s.maxDurationSec) {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": fmt.Sprintf("clip duration exceeds maximum of %d seconds", s.maxDurationSec),
		})
		return
	}

	file, _, err := r.FormFile("video")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing video file field"})
		return
	}
	defer file.Close()

	videoBytes, err := io.ReadAll(io.LimitReader(file, s.maxVideoBytes+1))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to read uploaded video"})
		return
	}
	if int64(len(videoBytes)) > s.maxVideoBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{
			"error": fmt.Sprintf("video exceeds max limit of %d MB", s.maxVideoBytes/(1024*1024)),
		})
		return
	}
	if len(videoBytes) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "uploaded video is empty"})
		return
	}

	lang := strings.ToLower(strings.TrimSpace(r.FormValue("lang")))
	if lang != "pt" && lang != "en" && lang != "es" {
		lang = "pt"
	}

	code, err := s.store.Create(PendingClip{
		VideoBytes: videoBytes,
		Start:      time.Duration(startSec * float64(time.Second)),
		Duration:   time.Duration(durSec * float64(time.Second)),
		Lang:       lang,
	})
	if err != nil {
		if errors.Is(err, ErrStoreFull) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "server busy, try again shortly"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create claim code"})
		return
	}

	waURL := ""
	if s.botPhone != "" {
		waURL = fmt.Sprintf("https://wa.me/%s?text=%s", url.PathEscape(s.botPhone), url.QueryEscape(code))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"code":           code,
		"wa_url":         waURL,
		"expires_in_sec": int(s.store.ttl.Seconds()),
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
