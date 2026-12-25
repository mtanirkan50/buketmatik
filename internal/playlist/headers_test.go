package playlist

import (
	"maps"
	"strings"
	"testing"
)

// Playlists say in five ways which headers the player has to send; Enigma2
// knows one.
func TestHeadersForThePlayer(t *testing.T) {
	const list = `#EXTM3U
#EXTINF:-1,Plain
http://h/plain.ts
#EXTINF:-1,VLC
#EXTVLCOPT:http-user-agent=Mozilla/5.0 (X11; Linux) A=B
#EXTVLCOPT:http-referrer=https://site.example/tv?a=1&b=2
#EXTVLCOPT:network-caching=1000
https://h/vlc.m3u8?token=1
#EXTINF:-1,After
http://h/after.ts
#EXTINF:-1,Kodi
http://h/kodi.m3u8|User-Agent=Mozilla%2F5.0%20(X11)&Referer=https%3A%2F%2Fsite.example%2F&seekable=0
#EXTVLCOPT:http-user-agent=Before the name
#EXTINF:-1,Early
http://h/early.ts
#EXTINF:-1 http-user-agent="Attribute/1.0" http-referrer="https://attr.example/",Attributes
http://h/attr.ts
#EXTINF:-1,JSON
#EXTHTTP:{"User-Agent":"Json/1.0","Cookie":"a=1"}
http://h/json.ts
#EXTINF:-1,Enigma2
#EXTVLCOPT:http-user-agent=Not this one
http://h/e2.ts#User-Agent=Own
#EXTINF:-1,Movie
http://h/movie/1.mkv|User-Agent=x
`
	want := map[string]string{
		"Plain":      "http://h/plain.ts",
		"VLC":        "https://h/vlc.m3u8?token=1#User-Agent=Mozilla/5.0 (X11; Linux) A=B&Referer=https://site.example/tv?a=1%26b=2",
		"After":      "http://h/after.ts",
		"Kodi":       "http://h/kodi.m3u8#User-Agent=Mozilla/5.0 (X11)&Referer=https://site.example/",
		"Early":      "http://h/early.ts#User-Agent=Before the name",
		"Attributes": "http://h/attr.ts#User-Agent=Attribute/1.0&Referer=https://attr.example/",
		"JSON":       "http://h/json.ts#Cookie=a=1&User-Agent=Json/1.0",
		"Enigma2":    "http://h/e2.ts#User-Agent=Own",
	}
	res, err := ParseM3U(strings.NewReader(list))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range res.Channels {
		got[c.Name] = c.URL
	}
	for name, u := range want {
		if got[name] != u {
			t.Errorf("%s: %q, want %q", name, got[name], u)
		}
	}
	if len(got) != len(want) {
		t.Errorf("channels = %v", got)
	}

	base, headers := SplitHeaders(got["Attributes"])
	if base != "http://h/attr.ts" || !maps.Equal(headers, map[string]string{"User-Agent": "Attribute/1.0", "Referer": "https://attr.example/"}) {
		t.Errorf("split = %q %v", base, headers)
	}
	if base, headers := SplitHeaders("http://h/a.ts"); base != "http://h/a.ts" || len(headers) != 0 {
		t.Errorf("split = %q %v", base, headers)
	}
}
