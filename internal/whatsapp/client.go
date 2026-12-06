package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/mdp/qrterminal/v3"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite" // Pure-Go SQLite driver (CGO_ENABLED=0 compatible)
)

const (
	// maxMessageAge drops stale backlog messages received after reconnect to avoid flood bans.
	maxMessageAge = 5 * time.Minute
)

// Bot wraps a whatsmeow client and its SQLite session container.
type Bot struct {
	client         *whatsmeow.Client
	container      *sqlstore.Container
	logger         *slog.Logger
	maxDurationSec int
}

// NewBot opens the pure-Go SQLite session store (with WAL + busy_timeout) and prepares the WhatsApp client.
func NewBot(ctx context.Context, dbPath string, maxDurationSec int, logger *slog.Logger) (*Bot, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("create session db dir: %w", err)
	}

	// WAL allows concurrent reads alongside writes; busy_timeout prevents immediate SQLITE_BUSY errors.
	dsn := fmt.Sprintf(
		"file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)",
		dbPath,
	)

	container, err := sqlstore.New(ctx, "sqlite", dsn, nil)
	if err != nil {
		return nil, fmt.Errorf("open sqlite session store: %w", err)
	}

	device, err := container.GetFirstDevice(ctx)
	if err != nil {
		_ = container.Close()
		return nil, fmt.Errorf("load whatsapp device: %w", err)
	}

	client := whatsmeow.NewClient(device, nil)
	bot := &Bot{
		client:         client,
		container:      container,
		logger:         logger,
		maxDurationSec: maxDurationSec,
	}

	client.AddEventHandler(bot.handleEvent)
	return bot, nil
}

// Connect authenticates via terminal QR code on first run, or reconnects using the stored session.
func (b *Bot) Connect(ctx context.Context) error {
	if b.client.Store.ID == nil {
		qrChan, err := b.client.GetQRChannel(ctx)
		if err != nil {
			return fmt.Errorf("request qr channel: %w", err)
		}
		if err := b.client.Connect(); err != nil {
			return fmt.Errorf("connect whatsapp for qr login: %w", err)
		}

		for evt := range qrChan {
			switch evt.Event {
			case "code":
				b.logger.Info("scan the QR code in WhatsApp > Linked Devices")
				qrterminal.GenerateHalfBlock(evt.Code, qrterminal.L, os.Stdout)
			default:
				b.logger.Info("qr login event", "event", evt.Event)
			}
		}
		return nil
	}

	if err := b.client.Connect(); err != nil {
		return fmt.Errorf("connect whatsapp with existing session: %w", err)
	}
	b.logger.Info("connected to whatsapp using persisted session", "jid", b.client.Store.ID.String())
	return nil
}

// Close disconnects the WhatsApp websocket and flushes/closes the SQLite session store.
func (b *Bot) Close() error {
	b.client.Disconnect()
	if err := b.container.Close(); err != nil {
		return fmt.Errorf("close sqlite session store: %w", err)
	}
	return nil
}

func (b *Bot) handleEvent(evt any) {
	msg, ok := evt.(*events.Message)
	if !ok {
		return
	}
	b.handleMessage(msg)
}

func (b *Bot) handleMessage(msg *events.Message) {
	// Fail-fast guards: prevent self-reply loops, group/status noise, and stale reconnect floods.
	if msg.Info.IsFromMe {
		return
	}
	if msg.Info.IsGroup || msg.Info.Chat.Server == types.BroadcastServer {
		return
	}
	if time.Since(msg.Info.Timestamp) > maxMessageAge {
		b.logger.Debug("ignoring stale message", "age", time.Since(msg.Info.Timestamp).Round(time.Second))
		return
	}

	text := extractText(msg.Message)
	cmd, err := ParseCommand(text, b.maxDurationSec)
	if err != nil {
		b.replyText(msg.Info.Chat, formatCommandError(err, cmd.Lang, b.maxDurationSec))
		return
	}

	switch cmd.Action {
	case ActionNone:
		return
	case ActionHelp:
		b.replyText(msg.Info.Chat, formatHelpMessage(cmd.Lang, b.maxDurationSec))
	case ActionSoundSticker:
		b.logger.Info("sound sticker command received",
			"sender", msg.Info.Sender.User,
			"lang", cmd.Lang,
			"start", cmd.Start.String(),
			"duration", cmd.Duration.String(),
			"has_video", msg.Message.GetVideoMessage() != nil,
			"has_url", cmd.URL != "",
		)
		// Phase 2 will enqueue this into the bounded ffmpeg worker pool.
		b.replyText(msg.Info.Chat, formatAckMessage(cmd.Lang, cmd.Start, cmd.Duration))
	}
}

func (b *Bot) replyText(chat types.JID, text string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err := b.client.SendMessage(ctx, chat, &waE2E.Message{
		Conversation: proto.String(text),
	})
	if err != nil {
		b.logger.Error("failed to send whatsapp reply", "chat", chat.String(), "error", err)
	}
}

func extractText(m *waE2E.Message) string {
	if m == nil {
		return ""
	}
	if conv := m.GetConversation(); conv != "" {
		return conv
	}
	if ext := m.GetExtendedTextMessage(); ext != nil {
		return ext.GetText()
	}
	if vid := m.GetVideoMessage(); vid != nil {
		return vid.GetCaption()
	}
	return ""
}

func formatHelpMessage(lang Lang, maxDurationSec int) string {
	switch lang {
	case LangEN:
		return fmt.Sprintf("Send a video with caption *!sound* or *!sound 0:05-0:10* (max %ds).\nWith a link: *!sound 0:42-0:47 https://...*", maxDurationSec)
	case LangES:
		return fmt.Sprintf("Envía un video con el texto *!sonido* o *!sonido 0:05-0:10* (máx. %ds).\nCon enlace: *!sonido 0:42-0:47 https://...*", maxDurationSec)
	default:
		return fmt.Sprintf("Envie um vídeo com a legenda *!som* ou *!som 0:05-0:10* (máx. %ds).\nExemplo com link: *!som 0:42-0:47 https://...*", maxDurationSec)
	}
}

func formatAckMessage(lang Lang, start, dur time.Duration) string {
	switch lang {
	case LangEN:
		return fmt.Sprintf("Request received (%s, duration %s). Media pipeline arrives in Phase 2!", start, dur)
	case LangES:
		return fmt.Sprintf("Solicitud recibida (%s, duración %s). ¡El pipeline de medios llega en la Fase 2!", start, dur)
	default:
		return fmt.Sprintf("Pedido recebido (%s, duração %s). O pipeline de mídia entra na Fase 2!", start, dur)
	}
}

func formatCommandError(err error, lang Lang, maxDurationSec int) string {
	switch {
	case errors.Is(err, ErrDurationExceeded):
		switch lang {
		case LangEN:
			return fmt.Sprintf("Clip is too long! Maximum duration is %d seconds.", maxDurationSec)
		case LangES:
			return fmt.Sprintf("¡El tramo es demasiado largo! El límite máximo es de %d segundos.", maxDurationSec)
		default:
			return fmt.Sprintf("Trecho muito longo! O limite máximo é de %d segundos.", maxDurationSec)
		}
	case errors.Is(err, ErrInvalidRange):
		switch lang {
		case LangEN:
			return "Invalid range. Use start-end format, e.g. *!sound 0:10-0:15*."
		case LangES:
			return "Rango inválido. Usa el formato inicio-fin, ej.: *!sonido 0:10-0:15*."
		default:
			return "Intervalo inválido. Use o formato início-fim, ex.: *!som 0:10-0:15*."
		}
	case errors.Is(err, ErrInvalidTimestamp):
		switch lang {
		case LangEN:
			return "Invalid timestamp. Use seconds or mm:ss, e.g. *!sound 0:42* or *!sound 0:42-0:47*."
		case LangES:
			return "Tiempo inválido. Usa segundos o mm:ss, ej.: *!sonido 0:42* o *!sonido 0:42-0:47*."
		default:
			return "Tempo inválido. Use segundos ou mm:ss, ex.: *!som 0:42* ou *!som 0:42-0:47*."
		}
	default:
		switch lang {
		case LangEN:
			return "Invalid command. Send *!help* for examples."
		case LangES:
			return "Comando inválido. Envía *!ayuda* para ver ejemplos."
		default:
			return "Comando inválido. Envie *!ajuda* para ver exemplos."
		}
	}
}
