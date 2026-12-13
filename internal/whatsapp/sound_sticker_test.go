package whatsapp

import (
	"bytes"
	"errors"
	"testing"

	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/domain"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func TestBuildSoundStickerMessageRoundTrip(t *testing.T) {
	webpUp := whatsmeow.UploadResponse{
		URL:           "https://mmg.whatsapp.net/webp",
		DirectPath:    "/v/webp",
		MediaKey:      bytes.Repeat([]byte{0x11}, 32),
		FileEncSHA256: bytes.Repeat([]byte{0x22}, 32),
		FileSHA256:    bytes.Repeat([]byte{0x33}, 32),
		FileLength:    12345,
	}
	opusUp := whatsmeow.UploadResponse{
		URL:           "https://mmg.whatsapp.net/opus",
		DirectPath:    "/v/opus",
		MediaKey:      bytes.Repeat([]byte{0x44}, 32),
		FileEncSHA256: bytes.Repeat([]byte{0x55}, 32),
		FileSHA256:    bytes.Repeat([]byte{0x66}, 32),
		FileLength:    6789,
	}
	sidecar := bytes.Repeat([]byte{0xAA}, 10)

	msg := BuildSoundStickerMessage(webpUp, opusUp, 5, sidecar)
	raw, err := proto.Marshal(msg)
	if err != nil {
		t.Fatalf("proto.Marshal failed: %v", err)
	}

	var decoded waE2E.Message
	if err := proto.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("proto.Unmarshal failed: %v", err)
	}

	inner := decoded.GetAudioStickerMessage().GetMessage().GetStickerMessage()
	if inner == nil {
		t.Fatal("expected AudioStickerMessage -> Message -> StickerMessage to be populated")
	}
	if !inner.GetIsAnimated() || inner.GetWidth() != 512 || inner.GetHeight() != 512 {
		t.Fatalf("unexpected sticker metadata: animated=%v w=%d h=%d", inner.GetIsAnimated(), inner.GetWidth(), inner.GetHeight())
	}

	audio := inner.GetAudioMessage()
	if audio == nil {
		t.Fatal("expected embedded AudioMessage inside StickerMessage")
	}
	if audio.GetSeconds() != 5 || audio.GetMimetype() != "audio/ogg; codecs=opus" {
		t.Fatalf("unexpected audio metadata: seconds=%d mime=%q", audio.GetSeconds(), audio.GetMimetype())
	}
	if !bytes.Equal(audio.GetStreamingSidecar(), sidecar) {
		t.Fatal("streaming sidecar mismatch after protobuf round-trip")
	}
}

func TestComputeStreamingSidecarMultiChunk(t *testing.T) {
	mediaKey := bytes.Repeat([]byte{0xAB}, 32)

	// 1 chunk (< 64 KiB) => 10 bytes.
	small := bytes.Repeat([]byte("OggS"), 100)
	scSmall, err := ComputeStreamingSidecar(small, mediaKey, nil)
	if err != nil {
		t.Fatalf("ComputeStreamingSidecar(small) error: %v", err)
	}
	if len(scSmall) != 10 {
		t.Fatalf("small sidecar len = %d, want 10", len(scSmall))
	}

	// 2 chunks (70 KiB) => 20 bytes.
	large := bytes.Repeat([]byte{0x5A}, 70*1024)
	scLarge, err := ComputeStreamingSidecar(large, mediaKey, nil)
	if err != nil {
		t.Fatalf("ComputeStreamingSidecar(large) error: %v", err)
	}
	if len(scLarge) != 20 {
		t.Fatalf("large sidecar len = %d, want 20", len(scLarge))
	}

	// Invalid expectedEncSHA256 must fail with ErrEncHashMismatch.
	wrongHash := bytes.Repeat([]byte{0xFF}, 32)
	if _, err := ComputeStreamingSidecar(small, mediaKey, wrongHash); !errors.Is(err, domain.ErrEncHashMismatch) {
		t.Fatalf("expected ErrEncHashMismatch, got %v", err)
	}
}
