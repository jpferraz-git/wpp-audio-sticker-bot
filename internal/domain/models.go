package domain

import "time"

// Action identifies the user intent parsed from a WhatsApp text/caption.
type Action int

const (
	ActionNone Action = iota
	ActionSoundSticker
	ActionHelp
	ActionClaimToken
)

// Lang identifies the reply language inferred from the command alias or web form.
type Lang string

const (
	LangPT Lang = "pt"
	LangEN Lang = "en"
	LangES Lang = "es"
)

// NormalizeLang falls back to Portuguese when an unsupported language code is provided.
func NormalizeLang(raw string) Lang {
	switch Lang(raw) {
	case LangEN:
		return LangEN
	case LangES:
		return LangES
	default:
		return LangPT
	}
}

// Command holds a validated user command parsed from a DM text or video caption.
type Command struct {
	Action   Action
	Lang     Lang
	Start    time.Duration
	Duration time.Duration
	HasRange bool
	URL      string
	Token    string
}

// MediaResult holds the encoded sticker animation and Opus audio ready for WhatsApp delivery.
type MediaResult struct {
	WebP        []byte
	Opus        []byte
	DurationSec uint32
}

// Job represents a single media conversion request queued for a worker goroutine.
type Job struct {
	ChatID     string
	Sender     string
	Lang       Lang
	VideoBytes []byte
	Start      time.Duration
	Duration   time.Duration
}

// PendingClip holds a trimmed video uploaded via the Web UI awaiting WhatsApp claim.
type PendingClip struct {
	VideoBytes []byte
	Start      time.Duration
	Duration   time.Duration
	Lang       Lang
	ExpiresAt  time.Time
}
