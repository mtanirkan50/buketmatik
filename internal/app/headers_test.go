package app

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Request headers a playlist asks for go where the channel is played: into
// the bouquet and into the TV catalog's player.
func TestPlaylistHeadersReachThePlayer(t *testing.T) {
	b := newBox(t, nil)
	src, err := b.AddUploadedSource("P", "", "p.m3u", strings.NewReader("#EXTM3U\n#EXTINF:-1,One\n"+
		"#EXTVLCOPT:http-user-agent=Player/1.0\n#EXTVLCOPT:http-referrer=https://site.example/\nhttp://h/one.ts?t=1\n"))
	if err != nil {
		t.Fatal(err)
	}
	b.ModifyBouquet(b.st.Bouquets[0].ID, b.GroupRefs(src.ID, ""), nil)
	ctx := context.Background()
	b.Apply(ctx) // no web interface: the files are written all the same
	files, _ := filepath.Glob(filepath.Join(b.dir, "e2", "userbouquet.buketmatik_*.tv"))
	var lines string
	for _, f := range files {
		data, _ := os.ReadFile(f)
		lines += string(data)
	}
	if !strings.Contains(lines, ":http%3a//h/one.ts?t=1#User-Agent=Player/1.0&Referer=https%3a//site.example/:One") {
		t.Fatalf("bouquets:\n%s", lines)
	}

	page, err := b.CatalogItems(ctx, src.ID, "itv", "", "", 1, false)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("catalog = %+v, %v", page, err)
	}
	play, err := b.CatalogPlay(ctx, src.ID, page.Items[0].Key)
	if err != nil || play.URL != "http://h/one.ts?t=1" ||
		!maps.Equal(play.Headers, map[string]string{"User-Agent": "Player/1.0", "Referer": "https://site.example/"}) {
		t.Fatalf("playback = %+v, %v", play, err)
	}

	// Another plugin's line has the address without the headers.
	if ch, err := b.ChannelForService("4097:0:1:0:0:0:0:0:0:0:http%3a//h/one.ts?t=1:One"); err != nil || ch.Item.Name != "One" {
		t.Fatalf("channel = %+v, %v", ch, err)
	}
}
