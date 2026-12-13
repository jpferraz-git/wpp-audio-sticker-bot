package whatsapp

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrInvalidTimestamp is wrapped when a timestamp token cannot be parsed as seconds or mm:ss / hh:mm:ss.
	ErrInvalidTimestamp = errors.New("invalid timestamp")

	// ErrInvalidRange is wrapped when end <= start or a range syntax is malformed.
	ErrInvalidRange = errors.New("invalid time range")

	// ErrDurationExceeded is wrapped when the requested clip duration exceeds the configured maximum.
	ErrDurationExceeded = errors.New("requested duration exceeds limit")
)

// Action identifies the user intent parsed from a WhatsApp text/caption.
type Action int

const (
	ActionNone Action = iota
	ActionSoundSticker
	ActionHelp
	ActionClaimToken
)

// Lang identifies the reply language inferred from the command alias.
type Lang string

const (
	LangPT Lang = "pt"
	LangEN Lang = "en"
	LangES Lang = "es"
)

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

// ParseCommand parses commands in PT/EN/ES (e.g. "!som", "!sound", "!sonido", "!ajuda", "!help", "!ayuda")
// as well as single-use Web UI claim tokens ("FIG-XXXXXX").
func ParseCommand(raw string, maxDurationSec int) (Command, error) {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return Command{Action: ActionNone}, nil
	}

	firstUpper := strings.ToUpper(fields[0])
	if strings.HasPrefix(firstUpper, "FIG-") && len(firstUpper) == 10 {
		return Command{Action: ActionClaimToken, Lang: LangPT, Token: firstUpper}, nil
	}

	var (
		action Action
		lang   Lang
	)

	switch strings.ToLower(fields[0]) {
	case "!ajuda", "!menu":
		return Command{Action: ActionHelp, Lang: LangPT}, nil
	case "!help":
		return Command{Action: ActionHelp, Lang: LangEN}, nil
	case "!ayuda":
		return Command{Action: ActionHelp, Lang: LangES}, nil
	case "!som", "!fs", "!audio", "!áudio":
		action, lang = ActionSoundSticker, LangPT
	case "!sound", "!snd":
		action, lang = ActionSoundSticker, LangEN
	case "!sonido", "!son":
		action, lang = ActionSoundSticker, LangES
	default:
		return Command{Action: ActionNone}, nil
	}

	cmd := Command{
		Action:   action,
		Lang:     lang,
		Start:    0,
		Duration: time.Duration(maxDurationSec) * time.Second,
	}

	for _, tok := range fields[1:] {
		if isHTTPURL(tok) {
			if cmd.URL == "" {
				cmd.URL = tok
			}
			continue
		}

		// Parse time token: either "start-end" or "start".
		start, dur, err := parseTimeSpec(tok, maxDurationSec)
		if err != nil {
			// Return cmd.Lang even on error so the caller can reply in the user's language.
			return Command{Lang: lang}, err
		}
		cmd.Start = start
		cmd.Duration = dur
		cmd.HasRange = true
	}

	return cmd, nil
}

func isHTTPURL(s string) bool {
	lower := strings.ToLower(s)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func parseTimeSpec(tok string, maxDurationSec int) (time.Duration, time.Duration, error) {
	maxDur := time.Duration(maxDurationSec) * time.Second

	if strings.Contains(tok, "-") {
		parts := strings.Split(tok, "-")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return 0, 0, fmt.Errorf("%w: %q (expected start-end, e.g. 0:42-0:47)", ErrInvalidRange, tok)
		}
		start, err := parseTimestamp(parts[0])
		if err != nil {
			return 0, 0, err
		}
		end, err := parseTimestamp(parts[1])
		if err != nil {
			return 0, 0, err
		}
		if end <= start {
			return 0, 0, fmt.Errorf("%w: end (%s) must be greater than start (%s)", ErrInvalidRange, parts[1], parts[0])
		}
		dur := end - start
		if dur > maxDur {
			return 0, 0, fmt.Errorf("%w: %ds > max %ds", ErrDurationExceeded, int(dur.Seconds()), maxDurationSec)
		}
		return start, dur, nil
	}

	start, err := parseTimestamp(tok)
	if err != nil {
		return 0, 0, err
	}
	return start, maxDur, nil
}

// parseTimestamp accepts "42", "42s", "0:42", or "1:02:03" and rejects negative or out-of-range fields.
func parseTimestamp(s string) (time.Duration, error) {
	trimmed := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), "s")
	if trimmed == "" || strings.HasPrefix(trimmed, "-") {
		return 0, fmt.Errorf("%w: %q", ErrInvalidTimestamp, s)
	}

	parts := strings.Split(trimmed, ":")
	switch len(parts) {
	case 1:
		sec, err := strconv.Atoi(parts[0])
		if err != nil || sec < 0 {
			return 0, fmt.Errorf("%w: %q", ErrInvalidTimestamp, s)
		}
		return time.Duration(sec) * time.Second, nil
	case 2:
		min, err1 := strconv.Atoi(parts[0])
		sec, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil || min < 0 || sec < 0 || sec >= 60 {
			return 0, fmt.Errorf("%w: %q", ErrInvalidTimestamp, s)
		}
		return time.Duration(min*60+sec) * time.Second, nil
	case 3:
		hr, err1 := strconv.Atoi(parts[0])
		min, err2 := strconv.Atoi(parts[1])
		sec, err3 := strconv.Atoi(parts[2])
		if err1 != nil || err2 != nil || err3 != nil || hr < 0 || min < 0 || min >= 60 || sec < 0 || sec >= 60 {
			return 0, fmt.Errorf("%w: %q", ErrInvalidTimestamp, s)
		}
		return time.Duration(hr*3600+min*60+sec) * time.Second, nil
	default:
		return 0, fmt.Errorf("%w: %q", ErrInvalidTimestamp, s)
	}
}
