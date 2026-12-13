package web

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/domain"
)

func buildUploadRequest(t *testing.T, videoPayload []byte, startSec, endSec string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)

	_ = mw.WriteField("start_sec", startSec)
	_ = mw.WriteField("end_sec", endSec)
	_ = mw.WriteField("lang", "en")

	part, err := mw.CreateFormFile("video", "clip.mp4")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = part.Write(videoPayload)
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestWebUploadAndSingleUseTokenClaim(t *testing.T) {
	store := NewTokenStore(5*time.Minute, 10)
	srv := NewServer(":0", "5511999999999", 1, 10, store, slog.New(slog.NewTextHandler(io.Discard, nil)))

	req := buildUploadRequest(t, []byte("fake-mp4-bytes"), "2", "7")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Code  string `json:"code"`
		WaURL string `json:"wa_url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode json: %v", err)
	}
	if !strings.HasPrefix(resp.Code, "FIG-") {
		t.Fatalf("code = %q, want FIG- prefix", resp.Code)
	}
	if !strings.Contains(resp.WaURL, "https://wa.me/5511999999999?text="+resp.Code) {
		t.Fatalf("unexpected wa_url = %q", resp.WaURL)
	}

	// Token must be single-use: first Consume succeeds, second returns false.
	clip, ok := store.Consume(resp.Code)
	if !ok {
		t.Fatalf("expected token %q to be consumable", resp.Code)
	}
	if clip.Start != 2*time.Second || clip.Duration != 5*time.Second || clip.Lang != domain.LangEN {
		t.Fatalf("unexpected clip metadata: %+v", clip)
	}
	if _, ok := store.Consume(resp.Code); ok {
		t.Fatalf("token %q should not be reusable", resp.Code)
	}
}

func TestWebUploadGuardsMaxBytesAndDuration(t *testing.T) {
	store := NewTokenStore(5*time.Minute, 10)
	srv := NewServer(":0", "", 1, 10, store, slog.New(slog.NewTextHandler(io.Discard, nil)))

	// Exceeding maxDurationSec (10s) => 400 Bad Request.
	reqDur := buildUploadRequest(t, []byte("abc"), "0", "25")
	recDur := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recDur, reqDur)
	if recDur.Code != http.StatusBadRequest {
		t.Fatalf("duration overflow status = %d, want 400", recDur.Code)
	}

	// Exceeding maxVideoMB (1 MB) => 413 Request Entity Too Large.
	big := bytes.Repeat([]byte("A"), 2*1024*1024+1024)
	reqBig := buildUploadRequest(t, big, "0", "5")
	recBig := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recBig, reqBig)
	if recBig.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized upload status = %d, want 413", recBig.Code)
	}
}

func TestWebIndexAndHealthz(t *testing.T) {
	store := NewTokenStore(time.Minute, 5)
	srv := NewServer(":0", "", 1, 10, store, slog.New(slog.NewTextHandler(io.Discard, nil)))

	recIdx := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recIdx, httptest.NewRequest(http.MethodGet, "/", nil))
	if recIdx.Code != http.StatusOK || !strings.Contains(recIdx.Body.String(), "Figurinha com Áudio") {
		t.Fatalf("index status=%d body missing title", recIdx.Code)
	}

	recHealth := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recHealth, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if recHealth.Code != http.StatusOK {
		t.Fatalf("healthz status=%d, want 200", recHealth.Code)
	}
}
