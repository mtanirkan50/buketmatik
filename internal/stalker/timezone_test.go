package stalker

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectTimezone(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	tzFile := filepath.Join(dir, "timezone")
	if err := os.WriteFile(tzFile, []byte("Europe/Istanbul\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	emptyFile := filepath.Join(dir, "empty")
	if err := os.WriteFile(emptyFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name, env, tzFile string
		want              string
	}{
		{"TZ wins", "Asia/Baku", tzFile, "Asia/Baku"},
		{"TZ with colon", ":Europe/Kiev", missing, "Europe/Kiev"},
		{"timezone file", "", tzFile, "Europe/Istanbul"},
		{"nothing known", "", missing, fallbackTimezone},
		{"empty file", "", emptyFile, fallbackTimezone},
		{"UTC is not a place", "UTC", missing, fallbackTimezone},
		{"POSIX string", "EST5EDT", missing, fallbackTimezone},
		{"unknown zone", "Mars/Olympus", missing, fallbackTimezone},
		{"path escape", "../../etc/passwd", missing, fallbackTimezone},
	}
	for _, c := range cases {
		if got := detectTimezone(c.env, c.tzFile, missing); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestDetectTimezoneFollowsLocaltimeLink(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "localtime")
	if err := os.Symlink("/usr/share/zoneinfo/Europe/Istanbul", link); err != nil {
		t.Skipf("symlinks unavailable here: %v", err)
	}
	if got := detectTimezone("", filepath.Join(dir, "missing"), link); got != "Europe/Istanbul" {
		t.Fatalf("got %q", got)
	}
}
