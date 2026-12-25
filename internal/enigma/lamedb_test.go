package enigma

import (
	"os"
	"path/filepath"
	"testing"
)

const lamedb4 = "eDVB services /4/\ntransponders\n00c00000:03fb:0001\n\ts 11493750:22000000:0:3:192:2:0:1:2\n/\nend\nservices\n" +
	"283d:00c00000:03fb:0001:25:0\nDas Erste HD\np:ARD,c:0013ec,f:40\n" +
	"2b66:00c00000:03f3:0001:25:0\n\u0086ZDF\u0087 HD\np:ZDFvision\n" +
	"0001:00820000:0001:0085:1:0\n\np:nothing\n" +
	"end\nHave a lot of bugs!\n"

const lamedb5 = "eDVB services /5/\n# Transponders: t:dvb_namespace:transport_stream_id:original_network_id,FEPARMS\n" +
	"t:00c00000:03fb:0001,s:11493750:22000000:0:3:192:2:0:1:2\n" +
	"# Services: s:service_id:dvb_namespace:transport_stream_id:original_network_id:service_type:service_number:source_id,\"service_name\"\n" +
	"s:4461:01a40000:0c1c:013e:25:0:0,\"TRT 1 HD\",p:TRT,c:0000a1\n" +
	"s:0002:01a40000:0c1c:013e:1:0:0,\"Say \"Hi\"\"\n"

func TestServiceNames(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{"lamedb": lamedb4, "lamedb5": lamedb5} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	refs := map[string]string{
		"1:0:19:283D:3FB:1:C00000:0:0:0:":              "Das Erste HD",
		"1:0:19:2B66:3F3:1:C00000:0:0:0:":              "ZDF HD",
		"1:0:19:4461:C1C:13E:1A40000:0:0:0:":           "TRT 1 HD",
		"1:0:1:2:C1C:13E:1A40000:0:0:0:":               `Say "Hi"`,
		"1:0:1:1:1:85:820000:0:0:0:":                   "", // no name in the database
		"1:0:19:283D:3FB:1:820000:0:0:0:":              "", // the same numbers on another satellite
		"4097:0:1:283D:3FB:1:C00000:0:0:0:http%3a//x/": "",
		"1:0:1:0:0:0:0:0:0:0:http%3a//x/1.ts":          "",
		"1:64:1:0:0:0:0:0:0:0:":                        "",
		"garbage":                                      "",
	}
	var all []string
	for ref := range refs {
		all = append(all, ref)
	}
	names := ServiceNames(dir, all)
	for ref, want := range refs {
		if names[ref] != want {
			t.Errorf("%s: %q, want %q", ref, names[ref], want)
		}
	}
	if got := ServiceNames(t.TempDir(), all); len(got) != 0 {
		t.Errorf("without a database: %v", got)
	}
}
