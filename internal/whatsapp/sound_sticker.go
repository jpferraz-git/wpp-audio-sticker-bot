package whatsapp

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"golang.org/x/crypto/hkdf"
	"google.golang.org/protobuf/proto"
)

const (
	sidecarChunkSize = 64 * 1024
	sidecarMACLen    = 10
	waAudioKeyInfo   = "WhatsApp Audio Keys"
)

// ErrEncHashMismatch indicates the locally re-encrypted audio does not match WhatsApp's uploaded FileEncSHA256.
var ErrEncHashMismatch = errors.New("encrypted audio hash mismatch")

// BuildSoundStickerMessage constructs WhatsApp's native sound-sticker Protobuf envelope:
// Message.AudioStickerMessage (field 134) -> FutureProofMessage -> StickerMessage (field 26) -> AudioMessage (field 26).
func BuildSoundStickerMessage(
	webpUpload whatsmeow.UploadResponse,
	opusUpload whatsmeow.UploadResponse,
	durationSec uint32,
	sidecar []byte,
) *waE2E.Message {
	if durationSec == 0 {
		durationSec = 1
	}

	audioMsg := &waE2E.AudioMessage{
		URL:              proto.String(opusUpload.URL),
		DirectPath:       proto.String(opusUpload.DirectPath),
		MediaKey:         opusUpload.MediaKey,
		FileEncSHA256:    opusUpload.FileEncSHA256,
		FileSHA256:       opusUpload.FileSHA256,
		FileLength:       proto.Uint64(opusUpload.FileLength),
		Mimetype:         proto.String("audio/ogg; codecs=opus"),
		Seconds:          proto.Uint32(durationSec),
		PTT:              proto.Bool(false),
		StreamingSidecar: sidecar,
	}

	stickerMsg := &waE2E.StickerMessage{
		URL:           proto.String(webpUpload.URL),
		DirectPath:    proto.String(webpUpload.DirectPath),
		MediaKey:      webpUpload.MediaKey,
		FileEncSHA256: webpUpload.FileEncSHA256,
		FileSHA256:    webpUpload.FileSHA256,
		FileLength:    proto.Uint64(webpUpload.FileLength),
		Mimetype:      proto.String("image/webp"),
		Width:         proto.Uint32(512),
		Height:        proto.Uint32(512),
		IsAnimated:    proto.Bool(true),
		Audio: &waE2E.StickerMessage_AudioMessage{
			AudioMessage: audioMsg,
		},
	}

	return &waE2E.Message{
		AudioStickerMessage: &waE2E.FutureProofMessage{
			Message: &waE2E.Message{
				StickerMessage: stickerMsg,
			},
		},
	}
}

// ComputeStreamingSidecar computes WhatsApp's 64 KiB chunked HMAC-SHA256 sidecar (10 bytes per chunk)
// as a fallback when UploadResponse.StreamingSidecar is empty.
func ComputeStreamingSidecar(plaintext, mediaKey, expectedEncSHA256 []byte) ([]byte, error) {
	if len(mediaKey) == 0 {
		return nil, errors.New("empty media key")
	}

	// Derive 112 bytes via HKDF-SHA256: IV (16) || CipherKey (32) || MACKey (32) || RefKey (32).
	expanded := make([]byte, 112)
	reader := hkdf.New(sha256.New, mediaKey, nil, []byte(waAudioKeyInfo))
	if _, err := io.ReadFull(reader, expanded); err != nil {
		return nil, fmt.Errorf("derive whatsapp audio keys: %w", err)
	}
	iv := expanded[0:16]
	cipherKey := expanded[16:48]
	macKey := expanded[48:80]

	block, err := aes.NewCipher(cipherKey)
	if err != nil {
		return nil, fmt.Errorf("init aes cipher: %w", err)
	}

	padded := pkcs7Pad(plaintext, aes.BlockSize)
	encrypted := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(encrypted, padded)

	// Verify encrypted payload + 10-byte MAC matches WhatsApp's uploaded FileEncSHA256.
	fullMAC := hmacSHA256Truncated(macKey, iv, encrypted)
	encHash := sha256.New()
	encHash.Write(encrypted)
	encHash.Write(fullMAC)
	if len(expectedEncSHA256) > 0 && !hmac.Equal(encHash.Sum(nil), expectedEncSHA256) {
		return nil, ErrEncHashMismatch
	}

	var sidecar []byte
	for start := 0; start < len(encrypted); start += sidecarChunkSize {
		end := start + sidecarChunkSize
		if end > len(encrypted) {
			end = len(encrypted)
		}
		prev := iv
		if start > 0 {
			prev = encrypted[start-aes.BlockSize : start]
		}
		chunkMAC := hmacSHA256Truncated(macKey, prev, encrypted[start:end])
		sidecar = append(sidecar, chunkMAC...)
	}

	return sidecar, nil
}

func pkcs7Pad(data []byte, blockSize int) []byte {
	padLen := blockSize - (len(data) % blockSize)
	out := make([]byte, len(data)+padLen)
	copy(out, data)
	for i := len(data); i < len(out); i++ {
		out[i] = byte(padLen)
	}
	return out
}

func hmacSHA256Truncated(key, prefix, payload []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(prefix)
	mac.Write(payload)
	return mac.Sum(nil)[:sidecarMACLen]
}
