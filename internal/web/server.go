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

	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/domain"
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
	const multipartOverhead = 1 << 20
	r.Body = http.MaxBytesReader(w, r.Body, s.maxVideoBytes+multipartOverhead)

	if err := r.ParseMultipartForm(4 << 20); err != nil {
		status := http.StatusBadRequest
		msg := "invalid multipart upload"
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			status = http.StatusRequestEntityTooLarge
			msg = fmt.Sprintf("video exceeds max limit of %d MB", s.maxVideoBytes/(1024*1024))
		}
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	start, dur, err := parseTimeWindow(r, s.maxDurationSec)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	videoBytes, status, err := readUploadedVideo(r, s.maxVideoBytes)
	if err != nil {
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}

	code, err := s.store.Create(domain.PendingClip{
		VideoBytes: videoBytes,
		Start:      start,
		Duration:   dur,
		Lang:       domain.NormalizeLang(strings.ToLower(strings.TrimSpace(r.FormValue("lang")))),
	})
	if err != nil {
		status := http.StatusInternalServerError
		msg := "could not create claim code"
		if errors.Is(err, domain.ErrStoreFull) {
			status = http.StatusServiceUnavailable
			msg = "server busy, try again shortly"
		}
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"code":           code,
		"wa_url":         buildWhatsAppClaimURL(s.botPhone, code),
		"expires_in_sec": int(s.store.ttl.Seconds()),
	})
}

func parseTimeWindow(r *http.Request, maxDurationSec int) (time.Duration, time.Duration, error) {
	startSec, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue("start_sec")), 64)
	if err != nil || startSec < 0 {
		return 0, 0, errors.New("invalid start_sec")
	}
	endSec, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue("end_sec")), 64)
	if err != nil || endSec <= startSec {
		return 0, 0, errors.New("end_sec must be greater than start_sec")
	}
	durSec := endSec - startSec
	if durSec > float64(maxDurationSec) {
		return 0, 0, fmt.Errorf("clip duration exceeds maximum of %d seconds", maxDurationSec)
	}
	return time.Duration(startSec * float64(time.Second)), time.Duration(durSec * float64(time.Second)), nil
}

func readUploadedVideo(r *http.Request, maxVideoBytes int64) ([]byte, int, error) {
	file, _, err := r.FormFile("video")
	if err != nil {
		return nil, http.StatusBadRequest, errors.New("missing video file field")
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxVideoBytes+1))
	if err != nil {
		return nil, http.StatusInternalServerError, errors.New("failed to read uploaded video")
	}
	if int64(len(data)) > maxVideoBytes {
		return nil, http.StatusRequestEntityTooLarge, fmt.Errorf("video exceeds max limit of %d MB", maxVideoBytes/(1024*1024))
	}
	if len(data) == 0 {
		return nil, http.StatusBadRequest, errors.New("uploaded video is empty")
	}
	return data, http.StatusOK, nil
}

func buildWhatsAppClaimURL(botPhone, code string) string {
	if botPhone == "" {
		return ""
	}
	return fmt.Sprintf("https://wa.me/%s?text=%s", url.PathEscape(botPhone), url.QueryEscape(code))
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
