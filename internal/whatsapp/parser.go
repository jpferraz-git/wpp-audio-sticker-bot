package whatsapp

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/domain"
)

// ParseCommand parses commands in PT/EN/ES (e.g. "!som", "!sound", "!sonido", "!ajuda", "!help", "!ayuda")
// as well as single-use Web UI claim tokens ("FIG-XXXXXX").
func ParseCommand(raw string, maxDurationSec int) (domain.Command, error) {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return domain.Command{Action: domain.ActionNone}, nil
	}

	firstUpper := strings.ToUpper(fields[0])
	if strings.HasPrefix(firstUpper, "FIG-") && len(firstUpper) == 10 {
		return domain.Command{Action: domain.ActionClaimToken, Lang: domain.LangPT, Token: firstUpper}, nil
	}

	action, lang, ok := matchTrigger(strings.ToLower(fields[0]))
	if !ok {
		return domain.Command{Action: domain.ActionNone}, nil
	}
	if action == domain.ActionHelp {
		return domain.Command{Action: domain.ActionHelp, Lang: lang}, nil
	}

	cmd := domain.Command{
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

		start, dur, err := parseTimeSpec(tok, maxDurationSec)
		if err != nil {
			return domain.Command{Lang: lang}, err
		}
		cmd.Start = start
		cmd.Duration = dur
		cmd.HasRange = true
	}

	return cmd, nil
}

func matchTrigger(trigger string) (domain.Action, domain.Lang, bool) {
	switch trigger {
	case "!ajuda", "!menu":
		return domain.ActionHelp, domain.LangPT, true
	case "!help":
		return domain.ActionHelp, domain.LangEN, true
	case "!ayuda":
		return domain.ActionHelp, domain.LangES, true
	case "!som", "!fs", "!audio", "!áudio":
		return domain.ActionSoundSticker, domain.LangPT, true
	case "!sound", "!snd":
		return domain.ActionSoundSticker, domain.LangEN, true
	case "!sonido", "!son":
		return domain.ActionSoundSticker, domain.LangES, true
	default:
		return domain.ActionNone, "", false
	}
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
			return 0, 0, fmt.Errorf("%w: %q (expected start-end, e.g. 0:42-0:47)", domain.ErrInvalidRange, tok)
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
			return 0, 0, fmt.Errorf("%w: end (%s) must be greater than start (%s)", domain.ErrInvalidRange, parts[1], parts[0])
		}
		dur := end - start
		if dur > maxDur {
			return 0, 0, fmt.Errorf("%w: %ds > max %ds", domain.ErrDurationExceeded, int(dur.Seconds()), maxDurationSec)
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
		return 0, fmt.Errorf("%w: %q", domain.ErrInvalidTimestamp, s)
	}

	parts := strings.Split(trimmed, ":")
	switch len(parts) {
	case 1:
		sec, err := strconv.Atoi(parts[0])
		if err != nil || sec < 0 {
			return 0, fmt.Errorf("%w: %q", domain.ErrInvalidTimestamp, s)
		}
		return time.Duration(sec) * time.Second, nil
	case 2:
		min, err1 := strconv.Atoi(parts[0])
		sec, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil || min < 0 || sec < 0 || sec >= 60 {
			return 0, fmt.Errorf("%w: %q", domain.ErrInvalidTimestamp, s)
		}
		return time.Duration(min*60+sec) * time.Second, nil
	case 3:
		hr, err1 := strconv.Atoi(parts[0])
		min, err2 := strconv.Atoi(parts[1])
		sec, err3 := strconv.Atoi(parts[2])
		if err1 != nil || err2 != nil || err3 != nil || hr < 0 || min < 0 || min >= 60 || sec < 0 || sec >= 60 {
			return 0, fmt.Errorf("%w: %q", domain.ErrInvalidTimestamp, s)
		}
		return time.Duration(hr*3600+min*60+sec) * time.Second, nil
	default:
		return 0, fmt.Errorf("%w: %q", domain.ErrInvalidTimestamp, s)
	}
}
