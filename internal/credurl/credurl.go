// Package credurl knows where an address carries credentials: its user
// and password, query fields that hold a secret, a Subsonic sign-in, and
// path segments shaped name=value that are tokens. The station export
// leaves them out of the addresses it writes (external/radio), and the
// app log leaves them out of the text it keeps (RedactText). ddsonic (#139)
package credurl

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// Redacted stands in the log for what RedactText removes.
const Redacted = "<redacted>"

// Query field names, lower case without - _ or ., that carry credentials:
// credentialNames as they are, and any that has a credentialPart.
var (
	credentialNames = map[string]bool{
		"key": true, "sig": true, "auth": true, "pass": true, "pwd": true,
		"passwd": true, "jwt": true, "bearer": true, "session": true,
		"hmac": true, "authorization": true, "oauth": true, "md5": true,
		"hdnts": true, "hdnea": true, "hdntl": true,
		// SRT's encryption secret, which FFmpeg echoes when it refuses
		// an srt:// HLS segment (#139).
		"passphrase": true,
	}
	credentialParts = []string{
		"token", "secret", "password", "signature", "apikey", "accesskey",
		"credential", "privatekey", "sessionid", "authkey", "authsign", "xamz", "xgoog",
	}
)

// CredentialField reports whether a query field, its name and value
// unescaped, carries a credential.
func CredentialField(key, value string) bool {
	name := strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r == '.' {
			return -1
		}
		return unicode.ToLower(r)
	}, key)
	if credentialNames[name] {
		return true
	}
	for _, part := range credentialParts {
		if strings.Contains(name, part) {
			return true
		}
	}
	v := strings.ToLower(strings.TrimSpace(value))
	if strings.HasPrefix(v, "bearer ") || strings.HasPrefix(v, "basic ") || strings.Contains(v, "hmac=") {
		return true
	}
	// A web token: three dot-separated parts, the first a base64 JSON header.
	return strings.HasPrefix(value, "eyJ") && strings.Count(value, ".") == 2
}

// SubsonicAuth reports whether u is a Subsonic API address (Subsonic,
// Navidrome and the like) that signs in by its query: a /rest/ path, or a
// u field with a p or t field beside it.
func SubsonicAuth(u *url.URL) bool {
	return subsonicAuth(u.Path, u.RawQuery)
}

func subsonicAuth(path, rawQuery string) bool {
	q, _ := url.ParseQuery(strings.ReplaceAll(rawQuery, ";", "&"))
	_, user := q["u"]
	_, pass := q["p"]
	_, token := q["t"]
	return strings.Contains(path, "/rest/") || user && (pass || token)
}

// SubsonicField reports whether key is one of a Subsonic sign-in's fields:
// user, password, token and salt.
func SubsonicField(key string) bool {
	switch key {
	case "u", "p", "t", "s":
		return true
	}
	return false
}

// UnescapeQuery is s query-unescaped, or s as it is when it does not
// unescape.
func UnescapeQuery(s string) string {
	if v, err := url.QueryUnescape(s); err == nil {
		return v
	}
	return s
}

// urlInText is an absolute address as diagnostics write it: a scheme
// (FFmpeg's crypto+https and the like included) and :// up to white
// space or a quote. Trailing punctuation is the sentence's, not the
// address's (FFmpeg's "Error opening input file URL.", "URL: Server
// returned").
var urlInText = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.\-]*://[^\s'"<>` + "`" + `]+`)

// RedactText is s with the credentials each absolute address in it
// carries replaced by Redacted: its user and password, the value of each
// query field that carries a credential (CredentialField), a Subsonic
// sign-in's fields, a path segment's value where the segment is
// name=value and a credential (an Akamai path token), its fragment, and a
// query value that is itself an encoded address carrying any of these.
// The rest stays as written: scheme, host, port, path, other fields, and
// the text around it, so the cause a diagnostic gives is kept.
func RedactText(s string) string {
	if !strings.Contains(s, "://") {
		return s
	}
	return urlInText.ReplaceAllStringFunc(s, func(m string) string {
		end := len(strings.TrimRight(m, ".,:;)]}!"))
		return redactURL(m[:end]) + m[end:]
	})
}

// redactURL redacts one address in place, as written, without parsing
// and re-encoding it.
func redactURL(raw string) string {
	scheme, rest, _ := strings.Cut(raw, "://")
	var fragment string
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		rest, fragment = rest[:i], "#"+Redacted
	}
	var query string
	hasQuery := false
	if i := strings.IndexByte(rest, '?'); i >= 0 {
		rest, query, hasQuery = rest[:i], rest[i+1:], true
	}
	authority, path := rest, ""
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		authority, path = rest[:i], rest[i:]
	}
	if i := strings.LastIndexByte(authority, '@'); i >= 0 {
		authority = Redacted + authority[i:]
	}
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		if key, value, ok := strings.Cut(segment, "="); ok && CredentialField(UnescapeQuery(key), UnescapeQuery(value)) {
			segments[i] = key + "=" + Redacted
		}
	}
	path = strings.Join(segments, "/")
	out := scheme + "://" + authority + path
	if hasQuery {
		out += "?" + redactQuery(path, query)
	}
	return out + fragment
}

func redactQuery(path, query string) string {
	subsonic := subsonicAuth(path, query)
	fields := strings.Split(query, "&")
	for i, field := range fields {
		parts := strings.Split(field, ";")
		for j, part := range parts {
			key, value, ok := strings.Cut(part, "=")
			if !ok {
				continue
			}
			k, v := UnescapeQuery(key), UnescapeQuery(value)
			if CredentialField(k, v) || subsonic && SubsonicField(k) || strings.Contains(v, "://") && RedactText(v) != v {
				parts[j] = key + "=" + Redacted
			}
		}
		fields[i] = strings.Join(parts, ";")
	}
	return strings.Join(fields, "&")
}
