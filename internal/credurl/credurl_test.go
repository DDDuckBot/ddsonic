package credurl

import (
	"strings"
	"testing"
)

// Each case is a diagnostic as FFmpeg or Go writes it, with synthetic
// credentials, and the text the log keeps.
func TestRedactTextKeepsTheCauseAndNotTheCredentials(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"no address", "Invalid data found when processing input", "Invalid data found when processing input"},
		{"plain address kept", "Connection to tcp://127.0.0.1:8000 failed: Connection refused", "Connection to tcp://127.0.0.1:8000 failed: Connection refused"},
		{"FFmpeg quoted userinfo and signature",
			"[hls @ 0x1] Opening 'https://synthuser:synthpass@h.test/a/index.m3u8?sig=S1&id=7' for reading",
			"[hls @ 0x1] Opening 'https://<redacted>@h.test/a/index.m3u8?sig=<redacted>&id=7' for reading"},
		{"FFmpeg sentence end",
			"Error opening input file https://synthuser:synthpass@h.test/x.m3u8?token=T1.",
			"Error opening input file https://<redacted>@h.test/x.m3u8?token=<redacted>."},
		{"FFmpeg colon cause",
			"https://h.test/x.m3u8?X-Amz-Signature=S2: Server returned 403 Forbidden (access denied)",
			"https://h.test/x.m3u8?X-Amz-Signature=<redacted>: Server returned 403 Forbidden (access denied)"},
		{"Go url.Error quoting",
			`Get "http://synthuser:xxxxx@h.test:8000/live?api_key=K1": dial tcp 127.0.0.1:8000: connect: connection refused`,
			`Get "http://<redacted>@h.test:8000/live?api_key=<redacted>": dial tcp 127.0.0.1:8000: connect: connection refused`},
		{"encoded userinfo with raw at sign",
			"http://synth%40user:p%3As@ss@h.test/s",
			"http://<redacted>@h.test/s"},
		{"user only", "icecast://synthsource@h.test:8000/m", "icecast://<redacted>@h.test:8000/m"},
		{"protocol prefix and upper case", "CRYPTO+HTTPS://u:pw@h.test/k?Policy=P1&Signature=S7&Key-Pair-Id=KP1",
			"CRYPTO+HTTPS://<redacted>@h.test/k?Policy=P1&Signature=<redacted>&Key-Pair-Id=KP1"},
		{"encoded credential key", "https://h.test/x?access%5Ftoken=T2&q=1", "https://h.test/x?access%5Ftoken=<redacted>&q=1"},
		{"legacy semicolon fields", "http://h.test/x?a=1;auth=A1", "http://h.test/x?a=1;auth=<redacted>"},
		{"subsonic sign-in", "https://h.test/rest/stream.view?u=synthuser&t=T3&s=SALT&id=9",
			"https://h.test/rest/stream.view?u=<redacted>&t=<redacted>&s=<redacted>&id=9"},
		{"akamai path token", "https://h.test/hdnts=exp=1~hmac=H1/live/a.m3u8", "https://h.test/hdnts=<redacted>/live/a.m3u8"},
		{"web token value", "https://h.test/x?v=eyJhbGciOi.eyJzdWIi.SIG4", "https://h.test/x?v=<redacted>"},
		{"fragment", "https://h.test/x#access_token=T5", "https://h.test/x#<redacted>"},
		{"nested encoded address", "https://h.test/go?to=https%3A%2F%2Fsynthuser%3Asynthpass%40o.test%2F",
			"https://h.test/go?to=<redacted>"},
		{"nested plain address kept", "https://h.test/go?to=https%3A%2F%2Fo.test%2Fa", "https://h.test/go?to=https%3A%2F%2Fo.test%2Fa"},
		// FFmpeg refuses an HLS segment it may not open and echoes it,
		// SRT's encryption passphrase included. Exact name only.
		{"SRT passphrase", "[hls @ 0x1] URL srt://h.test:9/?passphrase=SYNTHPHRASE&latency=200 is not in allowed_segment_extensions",
			"[hls @ 0x1] URL srt://h.test:9/?passphrase=<redacted>&latency=200 is not in allowed_segment_extensions"},
		{"phrase kept", "https://h.test/s?phrase=hello", "https://h.test/s?phrase=hello"},
		{"several lines", "Opening 'http://u:pw@a.test/1' for reading\nOpening 'http://u:pw@b.test/2?sig=S6' for reading",
			"Opening 'http://<redacted>@a.test/1' for reading\nOpening 'http://<redacted>@b.test/2?sig=<redacted>' for reading"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := RedactText(c.in); got != c.want {
				t.Errorf("RedactText(%q)\n got %q\nwant %q", c.in, got, c.want)
			}
		})
	}
}

func TestRedactTextLeavesNoSyntheticSecret(t *testing.T) {
	in := "rtmp://synthuser:synthpass@h.test/app?secret=SYNTHSIG ftp://synthuser:synthpass@h.test/f sftp://synthuser@h.test/f"
	got := RedactText(in)
	for _, s := range []string{"synthuser", "synthpass", "SYNTHSIG"} {
		if strings.Contains(got, s) {
			t.Errorf("kept %q: %q", s, got)
		}
	}
}
