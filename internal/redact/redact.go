// Package redact hides logins in texts that leave the service: log lines,
// error messages and the diagnostics file a user may post in a forum. IPTV
// addresses carry the subscription in the query or the path, and Go's
// network errors quote the whole address.
package redact

import (
	"net/url"
	"regexp"
	"strings"
)

// Hidden replaces a secret.
const Hidden = "***"

var (
	// scheme://user:password@host
	userinfo = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)[^/\s@"'<>]+@`)
	// ?username=…&password=…, also after ';' and in cookies ("mac=…; token=…")
	field = regexp.MustCompile(`(?i)(^|[?&;,\s"'{(])((?:user(?:name)?|login|pass(?:word|wd)?|pwd|[a-z_]*token|api_?key|key|secret|auth|signature|sig|hash|sn|serial(?:number)?|device_?id2?|web-password)"?\s*[=:]\s*"?)([^&\s"'#;,<>)}]+)`)
	// Xtream: /live/user/password/123.ts, /movie/…, /series/…, /timeshift/…
	xtream = regexp.MustCompile(`(?i)(/(?:live|movie|movies|series|timeshift|streaming|hls)/)[^/\s"'?#]+/[^/\s"'?#]+/`)
	// Xtream's short form: http://host:port/user/password/123(.ts)
	short = regexp.MustCompile(`(?i)(://[^/\s"']+/)[^/\s"'?#]+/[^/\s"'?#]+/(\d+(?:\.[a-z0-9]{1,5})?)(["'\s?#),;]|$)`)
	// 00:1A:79:12:34:56, also as 00%3A1A%3A…: the maker's half stays, it
	// tells a MAG address from the receiver's own
	mac = regexp.MustCompile(`(?i)\b([0-9a-f]{2})(:|-|%3a)([0-9a-f]{2})(?::|-|%3a)([0-9a-f]{2})(?:(?::|-|%3a)[0-9a-f]{2}){3}\b`)
	// Authorization: Bearer …, Basic …
	bearer = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[a-z0-9+/=._~-]{6,}`)
)

// Text hides user names, passwords, tokens and MAC addresses in s.
func Text(s string) string {
	if s == "" {
		return s
	}
	s = userinfo.ReplaceAllString(s, "${1}"+Hidden+"@")
	s = bearer.ReplaceAllString(s, "${1} "+Hidden)
	s = field.ReplaceAllString(s, "${1}${2}"+Hidden)
	s = xtream.ReplaceAllString(s, "${1}"+Hidden+"/"+Hidden+"/")
	s = short.ReplaceAllString(s, "${1}"+Hidden+"/"+Hidden+"/${2}${3}")
	return mac.ReplaceAllString(s, "${1}${2}${3}${2}${4}${2}xx${2}xx${2}xx")
}

// Site is an address without its path and query: many providers put the login
// there in a form nobody else could recognize.
func Site(address string) string {
	u, err := url.Parse(strings.TrimSpace(address))
	switch {
	case address == "":
		return ""
	case err != nil:
		return Hidden
	case u.Host == "": // a file on the receiver
		return Text(address)
	case u.Path == "" && u.RawQuery == "":
		return u.Scheme + "://" + u.Host
	}
	return u.Scheme + "://" + u.Host + "/" + Hidden
}

// ordinary are the words that addresses of playlists and guides have in
// common; hiding them would only make a text unreadable.
var ordinary = regexp.MustCompile(`(?i)^(?:playlists?|lists?|channels?|live|tv|iptv|streams?|epg|guide|xmltv|get|index|portal|stalker_portal|player_api|api|m3u(?:8|_plus)?|hls|mpegts|output|download|public|files?|raw|main|master)(?:\.[a-z0-9]{1,5}){0,2}$`)

// Parts are the pieces of an address that can be a login, for Values.
func Parts(address string) []string {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil {
		return []string{address}
	}
	if u.Host == "" {
		return nil
	}
	var out []string
	add := func(v string) {
		if v == "" || ordinary.MatchString(v) {
			return
		}
		out = append(out, v)
		for _, form := range []string{url.PathEscape(v), url.QueryEscape(v)} {
			if form != v {
				out = append(out, form)
			}
		}
	}
	if u.User != nil {
		password, _ := u.User.Password()
		add(u.User.Username())
		add(password)
	}
	for _, values := range u.Query() {
		for _, v := range values {
			add(v)
		}
	}
	for _, part := range strings.Split(u.Path, "/") {
		add(part)
	}
	return out
}

// Values hides the given secrets wherever they appear, whatever the text
// around them looks like. Very short ones are skipped: hiding every "1"
// would only garble the text.
func Values(s string, secrets ...string) string {
	for _, v := range secrets {
		if len(v) >= 4 {
			s = strings.ReplaceAll(s, v, Hidden)
		}
	}
	return s
}
