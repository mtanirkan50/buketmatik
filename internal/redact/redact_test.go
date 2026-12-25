package redact

import (
	"sort"
	"strings"
	"testing"
)

func TestTextHidesLogins(t *testing.T) {
	secrets := []string{"SECRETUSER", "SECRETPASS", "SECRETTOKEN", "12:34:56", "12%3A34%3A56"}
	for _, line := range []string{
		`playlist "Main": Could not connect: Get "http://host.example:8080/get.php?username=SECRETUSER&password=SECRETPASS&type=m3u_plus&output=ts": dial tcp: lookup host.example: no such host`,
		`Get "http://host.example/player_api.php?password=SECRETPASS&username=SECRETUSER": EOF`,
		`http://SECRETUSER:SECRETPASS@host.example/list.m3u`,
		`http://host.example:80/live/SECRETUSER/SECRETPASS/1234.ts`,
		`http://host.example:80/SECRETUSER/SECRETPASS/1234`,
		`http://host.example:80/SECRETUSER/SECRETPASS/1234.ts?x=1`,
		`http://host.example/movie/SECRETUSER/SECRETPASS/77.mkv`,
		`Get "http://portal.example/portal.php?type=itv&action=create_link&token=SECRETTOKEN&JsHttpRequest=1-xml"`,
		`cookie mac=00:1A:79:12:34:56; stb_lang=en; token=SECRETTOKEN`,
		`cookie mac=00%3A1A%3A79%3A12%3A34%3A56; stb_lang=en`,
		`Authorization: Bearer SECRETTOKEN`,
		`{"username":"SECRETUSER","password":"SECRETPASS"}`,
		`play_token=SECRETTOKEN`,
	} {
		got := Text(line)
		for _, s := range secrets {
			if strings.Contains(got, s) {
				t.Errorf("%q still in %q", s, got)
			}
		}
	}
}

func TestTextKeepsWhatHelps(t *testing.T) {
	for in, want := range map[string]string{
		"playlist \"Main\" updated: 1802 channels":                                               "playlist \"Main\" updated: 1802 channels",
		"Get \"http://host.example:8080/x\": dial tcp 1.2.3.4:8080: connect: connection refused": "Get \"http://host.example:8080/x\": dial tcp 1.2.3.4:8080: connect: connection refused",
		"2026/12/25 04:00:02 guide: 83 of 89 channels, 5120 programmes":                          "2026/12/25 04:00:02 guide: 83 of 89 channels, 5120 programmes",
		"picons: 80 of 80 channels in /usr/share/enigma2/picon":                                  "picons: 80 of 80 channels in /usr/share/enigma2/picon",
		"stalker 00:1A:79:12:34:56":                                                              "stalker 00:1A:79:xx:xx:xx",
		"https://github.com/mtanirkan50/buketmatik/releases/tag/v1.1.0":                          "https://github.com/mtanirkan50/buketmatik/releases/tag/v1.1.0",
	} {
		if got := Text(in); got != want {
			t.Errorf("Text(%q)\n = %q\nwant %q", in, got, want)
		}
	}
}

func TestSite(t *testing.T) {
	for in, want := range map[string]string{
		"":                         "",
		"http://host.example:8080": "http://host.example:8080",
		"http://u:p@host.example/playlist/name/secret/m3u_plus?a=b": "http://host.example/***",
		"https://host.example?token=x":                              "https://host.example/***",
		"file:///media/hdd/list.m3u":                                "file:///media/hdd/list.m3u",
		"http://host.example/\x7f":                                  "***",
	} {
		if got := Site(in); got != want {
			t.Errorf("Site(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParts(t *testing.T) {
	for in, want := range map[string]string{
		"http://h.example/playlist/some name/secret/m3u_plus?output=mpegts&key=k1k2": "k1k2 secret some name some%20name some+name",
		"http://h.example/get.php?username=anna&password=p%26q&type=m3u_plus":        "anna p%26q p&q",
		"https://user:word@h.example/live/tv_anna.m3u8":                              "tv_anna.m3u8 user word",
		"http://h.example:8080/c/":                                                   "c",
		"file:///media/hdd/list.m3u":                                                 "",
	} {
		got := Parts(in)
		sort.Strings(got)
		if s := strings.Join(got, " "); s != want {
			t.Errorf("Parts(%q)\n = %q\nwant %q", in, s, want)
		}
	}
}

func TestValues(t *testing.T) {
	if got := Values("a hunter22 b x", "hunter22", "x"); got != "a *** b x" {
		t.Fatal(got)
	}
}
