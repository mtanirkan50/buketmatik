package playlist

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
)

// playerHeader is a request header a playlist wants the player to send.
type playerHeader struct{ name, value string }

// headerNames are the ones Enigma2's players send, by the names playlists
// use for them.
var headerNames = map[string]string{
	"user-agent": "User-Agent", "http-user-agent": "User-Agent",
	"referer": "Referer", "referrer": "Referer", "http-referer": "Referer", "http-referrer": "Referer",
	"origin": "Origin", "http-origin": "Origin",
	"cookie": "Cookie", "authorization": "Authorization",
}

// optionHeaders reads the lines between #EXTINF and the address:
// #EXTVLCOPT:http-user-agent=… and #EXTHTTP:{"User-Agent":"…"}.
func optionHeaders(line string) (out []playerHeader) {
	if opt, ok := strings.CutPrefix(line, "#EXTVLCOPT:"); ok {
		if name, value, ok := strings.Cut(opt, "="); ok {
			out = append(out, playerHeader{name, strings.Trim(strings.TrimSpace(value), `"`)})
		}
	} else if opt, ok := strings.CutPrefix(line, "#EXTHTTP:"); ok {
		var m map[string]string
		if json.Unmarshal([]byte(opt), &m) == nil {
			for name, value := range m {
				out = append(out, playerHeader{name, value})
			}
			slices.SortFunc(out, func(a, b playerHeader) int { return strings.Compare(a.name, b.name) })
		}
	}
	return out
}

// withHeaders puts headers behind the address the way Enigma2's players read
// them: url#User-Agent=…&Referer=…. They do not decode the values, so what
// would end one early is escaped. Kodi's form, url|User-Agent=…, becomes the
// same; what the address says itself wins.
func withHeaders(address string, headers []playerHeader) string {
	base, tail := splitTail(address)
	if kodi, ok := strings.CutPrefix(tail, "|"); ok {
		tail = ""
		var own []playerHeader
		for _, field := range strings.Split(kodi, "&") {
			name, value, _ := strings.Cut(field, "=")
			if v, err := url.PathUnescape(value); err == nil {
				value = v
			}
			own = append(own, playerHeader{name, value})
		}
		headers = append(own, headers...)
	}
	for _, h := range headers {
		name := headerNames[strings.ToLower(strings.TrimSpace(h.name))]
		value := strings.NewReplacer("&", "%26", "#", "%23", "\r", "", "\n", "").Replace(h.value)
		if _, have := SplitHeaders(base + tail); name == "" || value == "" || have[name] != "" {
			continue
		}
		if tail == "" {
			tail = "#"
		} else {
			tail += "&"
		}
		tail += name + "=" + value
	}
	return base + tail
}

// SplitHeaders takes the headers off an address of a playlist's channel.
func SplitHeaders(address string) (string, map[string]string) {
	base, tail := splitTail(address)
	headers := map[string]string{}
	if tail, ok := strings.CutPrefix(tail, "#"); ok {
		for _, field := range strings.Split(tail, "&") {
			if name, value, ok := strings.Cut(field, "="); ok && value != "" {
				headers[name] = value
			}
		}
	}
	return base, headers
}
