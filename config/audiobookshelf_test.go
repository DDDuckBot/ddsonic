package config

import "testing"

func TestAudiobookshelfIsSet(t *testing.T) {
	tests := []struct {
		name string
		cfg  AudiobookshelfConfig
		want bool
	}{
		{name: "empty", cfg: AudiobookshelfConfig{}, want: false},
		{name: "url only", cfg: AudiobookshelfConfig{URL: "https://abs"}, want: false},
		{name: "token only", cfg: AudiobookshelfConfig{Token: "t"}, want: false},
		{name: "url and token", cfg: AudiobookshelfConfig{URL: "https://abs", Token: "t"}, want: true},
		{name: "url and user only", cfg: AudiobookshelfConfig{URL: "https://abs", User: "u"}, want: false},
		{name: "url and credentials", cfg: AudiobookshelfConfig{URL: "https://abs", User: "u", Password: "p"}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.cfg.IsSet(); got != tt.want {
				t.Fatalf("IsSet() = %v, want %v", got, tt.want)
			}
		})
	}
}
