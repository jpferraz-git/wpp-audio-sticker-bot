package whatsapp

import (
	"errors"
	"testing"
	"time"
)

func TestParseCommand(t *testing.T) {
	const maxSec = 10

	tests := []struct {
		name    string
		input   string
		want    Command
		wantErr error
	}{
		{
			name:  "plain text is ignored",
			input: "oi tudo bem",
			want:  Command{Action: ActionNone},
		},
		{
			name:  "web ui claim token",
			input: "fig-7k3m9q",
			want:  Command{Action: ActionClaimToken, Lang: LangPT, Token: "FIG-7K3M9Q"},
		},
		{
			name:  "help command PT",
			input: "!ajuda",
			want:  Command{Action: ActionHelp, Lang: LangPT},
		},
		{
			name:  "help command EN",
			input: "!help",
			want:  Command{Action: ActionHelp, Lang: LangEN},
		},
		{
			name:  "help command ES",
			input: "!ayuda",
			want:  Command{Action: ActionHelp, Lang: LangES},
		},
		{
			name:  "bare som command uses defaults",
			input: "!som",
			want:  Command{Action: ActionSoundSticker, Lang: LangPT, Start: 0, Duration: 10 * time.Second},
		},
		{
			name:  "english sound command with range",
			input: "!sound 0:10-0:15",
			want:  Command{Action: ActionSoundSticker, Lang: LangEN, Start: 10 * time.Second, Duration: 5 * time.Second, HasRange: true},
		},
		{
			name:  "spanish sonido command with start",
			input: "!sonido 0:20",
			want:  Command{Action: ActionSoundSticker, Lang: LangES, Start: 20 * time.Second, Duration: 10 * time.Second, HasRange: true},
		},
		{
			name:  "som with start timestamp in mm:ss",
			input: "!som 0:42",
			want:  Command{Action: ActionSoundSticker, Lang: LangPT, Start: 42 * time.Second, Duration: 10 * time.Second, HasRange: true},
		},
		{
			name:  "som with range and URL",
			input: "!som 0:42-0:47 https://youtube.com/watch?v=abc",
			want: Command{
				Action:   ActionSoundSticker,
				Lang:     LangPT,
				Start:    42 * time.Second,
				Duration: 5 * time.Second,
				HasRange: true,
				URL:      "https://youtube.com/watch?v=abc",
			},
		},
		{
			name:  "som with seconds suffix and hh:mm:ss",
			input: "!FS 1:00:00-1:00:08",
			want: Command{
				Action:   ActionSoundSticker,
				Lang:     LangPT,
				Start:    time.Hour,
				Duration: 8 * time.Second,
				HasRange: true,
			},
		},
		{
			name:    "end before start fails",
			input:   "!som 1:00-0:30",
			wantErr: ErrInvalidRange,
		},
		{
			name:    "equal start and end fails",
			input:   "!som 0:30-0:30",
			wantErr: ErrInvalidRange,
		},
		{
			name:    "duration exceeding max fails",
			input:   "!som 0:00-0:25",
			wantErr: ErrDurationExceeded,
		},
		{
			name:    "negative timestamp fails",
			input:   "!som -5",
			wantErr: ErrInvalidRange,
		},
		{
			name:    "invalid seconds >= 60 fails",
			input:   "!som 0:75",
			wantErr: ErrInvalidTimestamp,
		},
		{
			name:    "garbage token fails",
			input:   "!som banana",
			wantErr: ErrInvalidTimestamp,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseCommand(tc.input, maxSec)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("ParseCommand(%q) err = %v, want %v", tc.input, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseCommand(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("ParseCommand(%q) = %+v, want %+v", tc.input, got, tc.want)
			}
		})
	}
}
