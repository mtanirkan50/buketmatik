package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func listNames(b *Bouquet) string {
	var out []string
	for _, c := range b.Channels {
		out = append(out, c.Name)
	}
	return strings.Join(out, ",")
}

func TestListSortedLikeItsPlaylist(t *testing.T) {
	b := newBox(t, nil)
	b.playlist("One", "Two", "Three")
	b.mu.Lock()
	list := b.st.Bouquets[0]
	c := list.Channels
	list.Channels = []ChannelRef{c[2], {Source: c[0].Source, ID: "gone", Name: "Gone"}, c[1], c[0]}
	b.mu.Unlock()
	if err := b.SortBouquet(list.ID); err != nil {
		t.Fatal(err)
	}
	if got := listNames(list); got != "One,Two,Three,Gone" {
		t.Fatalf("order = %s", got)
	}
	if err := b.SortBouquet("nope"); err != ErrNotFound {
		t.Fatalf("a list that does not exist: %v", err)
	}
}

// Bouquets of satellite channels hold references only.
func TestReceiverBouquetNames(t *testing.T) {
	asked := 0
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		w.Write([]byte(`{"services":[{"servicereference":"1:0:19:1:2:3:C00000:0:0:0:","servicename":"From OpenWebif"},` +
			`{"servicereference":"1:0:19:283D:3FB:1:C00000:0:0:0:","servicename":"Not needed"}]}`))
	}))
	defer web.Close()
	b := newBox(t, func(_ *Config, s *Settings) { s.WebifURL = web.URL })
	write := func(name, data string) {
		if err := os.WriteFile(filepath.Join(b.dir, "e2", name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const known, unknown = "1:0:19:283D:3FB:1:C00000:0:0:0:", "1:0:19:1:2:3:C00000:0:0:0:"
	write("bouquets.tv", "#NAME TV\n#SERVICE 1:7:1:0:0:0:0:0:0:0:FROM BOUQUET \"userbouquet.sat.tv\" ORDER BY bouquet\n"+
		"#SERVICE 1:7:1:0:0:0:0:0:0:0:FROM BOUQUET \"userbouquet.mixed.tv\" ORDER BY bouquet\n")
	write("userbouquet.sat.tv", "#NAME Sat\n#SERVICE "+known+"\n#SERVICE 1:64:1:0:0:0:0:0:0:0:\n#DESCRIPTION News\n")
	write("userbouquet.mixed.tv", "#NAME Mixed\n#SERVICE "+known+"\n#SERVICE "+unknown+"\n")
	write("lamedb", "eDVB services /4/\ntransponders\nend\nservices\n283d:00c00000:03fb:0001:25:0\nDas Erste HD\np:ARD\nend\n")
	for id, want := range map[string]string{"userbouquet.sat.tv": "Das Erste HD,News", "userbouquet.mixed.tv": "Das Erste HD,From OpenWebif"} {
		asked = 0
		got, err := b.ReceiverBouquet(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, c := range got.Channels {
			names = append(names, c.Name)
		}
		if strings.Join(names, ",") != want {
			t.Errorf("%s: %v, want %s", id, names, want)
		}
		if id == "userbouquet.sat.tv" && asked != 0 {
			t.Error("the web interface was asked for names Enigma2's database has")
		}
	}
}
