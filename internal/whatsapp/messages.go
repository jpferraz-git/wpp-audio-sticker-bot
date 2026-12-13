package whatsapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/jpferraz-git/wpp-audio-sticker-bot/internal/domain"
)

type msgKey string

const (
	msgHelp             msgKey = "help"
	msgMissingVideo     msgKey = "missing_video"
	msgVideoTooLarge    msgKey = "video_too_large"
	msgRateLimited      msgKey = "rate_limited"
	msgQueueFull        msgKey = "queue_full"
	msgNoAudioTrack     msgKey = "no_audio"
	msgTimeout          msgKey = "timeout"
	msgGenericMediaErr  msgKey = "generic_media"
	msgDurationExceeded msgKey = "duration_exceeded"
	msgInvalidRange     msgKey = "invalid_range"
	msgInvalidTimestamp msgKey = "invalid_timestamp"
	msgInvalidCommand   msgKey = "invalid_command"
	msgInvalidToken     msgKey = "invalid_token"
)

// catalog centralizes PT/EN/ES templates in one table to avoid duplicated nested lang switches.
var catalog = map[msgKey]map[domain.Lang]string{
	msgHelp: {
		domain.LangPT: "Envie um vídeo com a legenda *!som* ou *!som 0:05-0:10* (máx. %ds).",
		domain.LangEN: "Send a video with caption *!sound* or *!sound 0:05-0:10* (max %ds).",
		domain.LangES: "Envía un video con el texto *!sonido* o *!sonido 0:05-0:10* (máx. %ds).",
	},
	msgMissingVideo: {
		domain.LangPT: "Anexe um vídeo com a legenda *!som* (ou *!som 0:05-0:10*).",
		domain.LangEN: "Attach a video with the caption *!sound* (or *!sound 0:05-0:10*).",
		domain.LangES: "Adjunta un video con el texto *!sonido* (o *!sonido 0:05-0:10*).",
	},
	msgVideoTooLarge: {
		domain.LangPT: "Vídeo muito grande! O limite máximo é de %d MB.",
		domain.LangEN: "Video is too large! Maximum size is %d MB.",
		domain.LangES: "¡El video es demasiado grande! El límite máximo es de %d MB.",
	},
	msgRateLimited: {
		domain.LangPT: "Muitos pedidos seguidos! Aguarde um minuto antes de tentar novamente.",
		domain.LangEN: "Too many requests! Please wait a minute before trying again.",
		domain.LangES: "¡Demasiadas solicitudes! Espera un minuto antes de intentar de nuevo.",
	},
	msgQueueFull: {
		domain.LangPT: "A fila está cheia agora. Tente novamente em alguns segundos!",
		domain.LangEN: "The queue is busy right now. Try again in a few seconds!",
		domain.LangES: "La cola está llena ahora. ¡Intenta de nuevo en unos segundos!",
	},
	msgNoAudioTrack: {
		domain.LangPT: "Esse vídeo não tem áudio para virar figurinha com som.",
		domain.LangEN: "This video has no audio track to turn into a sound sticker.",
		domain.LangES: "Este video no tiene pista de audio para crear una figurita con sonido.",
	},
	msgTimeout: {
		domain.LangPT: "O vídeo demorou demais para processar. Tente um trecho menor.",
		domain.LangEN: "Processing took too long. Try a shorter video or clip range.",
		domain.LangES: "El procesamiento tardó demasiado. Intenta con un video o tramo más corto.",
	},
	msgGenericMediaErr: {
		domain.LangPT: "Não foi possível processar esse vídeo. Tente outro clipe.",
		domain.LangEN: "Could not process this video. Please try another clip.",
		domain.LangES: "No se pudo procesar este video. Intenta con otro clip.",
	},
	msgDurationExceeded: {
		domain.LangPT: "Trecho muito longo! O limite máximo é de %d segundos.",
		domain.LangEN: "Clip is too long! Maximum duration is %d seconds.",
		domain.LangES: "¡El tramo es demasiado largo! El límite máximo es de %d segundos.",
	},
	msgInvalidRange: {
		domain.LangPT: "Intervalo inválido. Use o formato início-fim, ex.: *!som 0:10-0:15*.",
		domain.LangEN: "Invalid range. Use start-end format, e.g. *!sound 0:10-0:15*.",
		domain.LangES: "Rango inválido. Usa el formato inicio-fin, ej.: *!sonido 0:10-0:15*.",
	},
	msgInvalidTimestamp: {
		domain.LangPT: "Tempo inválido. Use segundos ou mm:ss, ex.: *!som 0:42* ou *!som 0:42-0:47*.",
		domain.LangEN: "Invalid timestamp. Use seconds or mm:ss, e.g. *!sound 0:42* or *!sound 0:42-0:47*.",
		domain.LangES: "Tiempo inválido. Usa segundos o mm:ss, ej.: *!sonido 0:42* o *!sonido 0:42-0:47*.",
	},
	msgInvalidCommand: {
		domain.LangPT: "Comando inválido. Envie *!ajuda* para ver exemplos.",
		domain.LangEN: "Invalid command. Send *!help* for examples.",
		domain.LangES: "Comando inválido. Envía *!ayuda* para ver ejemplos.",
	},
	msgInvalidToken: {
		domain.LangPT: "Código inválido ou expirado. Gere um novo código no site e envie novamente.",
		domain.LangEN: "Invalid or expired code. Generate a new code on the website and send it again.",
		domain.LangES: "Código inválido o expirado. Genera un nuevo código en la web y envíalo de nuevo.",
	},
}

func renderMsg(key msgKey, lang domain.Lang, args ...any) string {
	tmpl, ok := catalog[key][domain.NormalizeLang(string(lang))]
	if !ok {
		tmpl = catalog[key][domain.LangPT]
	}
	if len(args) == 0 {
		return tmpl
	}
	return fmt.Sprintf(tmpl, args...)
}

func formatQueueError(err error, lang domain.Lang) string {
	switch {
	case errors.Is(err, domain.ErrRateLimited):
		return renderMsg(msgRateLimited, lang)
	case errors.Is(err, domain.ErrQueueFull):
		return renderMsg(msgQueueFull, lang)
	default:
		return formatMediaError(err, lang)
	}
}

func formatMediaError(err error, lang domain.Lang) string {
	switch {
	case errors.Is(err, domain.ErrNoAudioTrack):
		return renderMsg(msgNoAudioTrack, lang)
	case errors.Is(err, context.DeadlineExceeded):
		return renderMsg(msgTimeout, lang)
	default:
		return renderMsg(msgGenericMediaErr, lang)
	}
}

func formatCommandError(err error, lang domain.Lang, maxDurationSec int) string {
	switch {
	case errors.Is(err, domain.ErrDurationExceeded):
		return renderMsg(msgDurationExceeded, lang, maxDurationSec)
	case errors.Is(err, domain.ErrInvalidRange):
		return renderMsg(msgInvalidRange, lang)
	case errors.Is(err, domain.ErrInvalidTimestamp):
		return renderMsg(msgInvalidTimestamp, lang)
	default:
		return renderMsg(msgInvalidCommand, lang)
	}
}
