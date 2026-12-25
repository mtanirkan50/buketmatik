package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGuideChosenByHand(t *testing.T) {
	b := newBox(t, nil)
	guide := filepath.Join(b.dir, "g.xml")
	os.WriteFile(guide, []byte(`<tv>
<channel id="trt1.tr"><display-name>TRT 1 HD</display-name></channel>
<channel id="trthaber.tr"><display-name>TRT Haber</display-name></channel>
<channel id="zdf.de"><display-name>ZDF</display-name></channel>
<programme start="`+at(0)+`" stop="`+at(1)+`" channel="trt1.tr"><title>Ana Haber</title></programme>
<programme start="`+at(0)+`" stop="`+at(1)+`" channel="zdf.de"><title>heute</title></programme>
</tv>`), 0o644)
	src, err := b.AddUploadedSource("P", "", "p.m3u", strings.NewReader("#EXTM3U url-tvg=\"file://"+filepath.ToSlash(guide)+"\"\n"+
		"#EXTINF:-1 tvg-id=\"zdf.de\",ZDF\nhttp://h/zdf.ts\n#EXTINF:-1 tvg-id=\"trt1\",Birinci Kanal\nhttp://h/trt.ts\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.SearchGuideIDs("trt", 10); err == nil {
		t.Fatal("a search before any guide was read")
	}
	var refs []ChannelRef
	for _, c := range b.Channels(src.ID, "", "", 0, 0).Items {
		refs = append(refs, ChannelRef{Source: c.Source, ID: c.ID})
	}
	b.ModifyBouquet(b.st.Bouquets[0].ID, refs, nil)
	ctx := context.Background()
	if err := b.RebuildEPG(ctx, true); err != nil {
		t.Fatal(err)
	}
	v := b.GuideChannels("", "", 0, 100)
	if v.Channels != 2 || v.Unmatched != 1 || v.Items[0].Guide != "zdf.de" {
		t.Fatalf("channels = %+v", v)
	}
	v = b.GuideChannels("unmatched", "", 0, 100)
	if v.Total != 1 || v.Items[0].Name != "Birinci Kanal" {
		t.Fatalf("without a guide = %+v", v)
	}
	missing := v.Items[0]

	ids, err := b.SearchGuideIDs("trt 1", 10)
	if err != nil || len(ids) == 0 || ids[0].ID != "trt1.tr" {
		t.Fatalf("search = %+v, %v", ids, err)
	}
	if all, _ := b.SearchGuideIDs("", 2); len(all) != 2 {
		t.Fatalf("limit: %+v", all)
	}
	if err := b.SetGuideMatch(missing.Source, missing.ID, "trt1.tr"); err != nil {
		t.Fatal(err)
	}
	if b.SetGuideMatch(missing.Source, "nope", "trt1.tr") == nil {
		t.Error("a channel that does not exist got a guide")
	}

	// The guide follows by itself, when no more choices were made.
	b.now = b.now.Add(time.Second)
	b.matchIfDue(ctx)
	if n := b.GuideChannels("unmatched", "", 0, 100).Unmatched; n != 1 {
		t.Fatalf("rebuilt too early: %d", n)
	}
	b.now = b.now.Add(matchPause)
	b.matchIfDue(ctx)
	v = b.GuideChannels("", "birinci", 0, 100)
	if v.Unmatched != 0 || v.Total != 1 || v.Items[0].Guide != "trt1.tr" || !v.Items[0].ByHand {
		t.Fatalf("after choosing: %+v", v)
	}
	if out, _ := os.ReadFile(b.EPGPath()); !strings.Contains(string(out), "Ana Haber") {
		t.Fatalf("guide:\n%s", out)
	}

	// Taken back, the playlist decides again.
	if err := b.SetGuideMatch(missing.Source, missing.ID, ""); err != nil {
		t.Fatal(err)
	}
	b.now = b.now.Add(2 * matchPause)
	b.matchIfDue(ctx)
	if v := b.GuideChannels("unmatched", "", 0, 100); v.Total != 1 || v.Items[0].ByHand {
		t.Fatalf("taken back: %+v", v)
	}
}

func TestGuideHoldsTheDaysAskedFor(t *testing.T) {
	b := newBox(t, nil)
	guide := filepath.Join(b.dir, "g.xml")
	var sb strings.Builder
	sb.WriteString(`<tv><channel id="a"><display-name>A</display-name></channel>`)
	for d := range 10 {
		sb.WriteString(`<programme start="` + at(24*d+1) + `" stop="` + at(24*d+2) + `" channel="a"><title>Day</title></programme>`)
	}
	os.WriteFile(guide, []byte(sb.String()+"</tv>"), 0o644)
	src, err := b.AddUploadedSource("P", "", "p.m3u", strings.NewReader("#EXTM3U url-tvg=\"file://"+filepath.ToSlash(guide)+"\"\n#EXTINF:-1 tvg-id=\"a\",A\nhttp://h/a.ts\n"))
	if err != nil {
		t.Fatal(err)
	}
	b.ModifyBouquet(b.st.Bouquets[0].ID, []ChannelRef{{Source: src.ID, ID: b.Channels(src.ID, "", "", 0, 0).Items[0].ID}}, nil)
	for days, want := range map[int]int{1: 1, 5: 5, 14: 10} {
		s := b.settings()
		s.EPGDays = days
		b.UpdateSettings(s)
		if err := b.RebuildEPG(context.Background(), false); err != nil {
			t.Fatal(err)
		}
		if n := b.View().EPG.Programmes; n != want {
			t.Errorf("%d days: %d programmes, want %d", days, n, want)
		}
	}
}
