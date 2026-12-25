package main

import (
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"
)

func TestConfiguredPort(t *testing.T) {
	dir := t.TempDir()
	if p := configuredPort("", dir); p != defaultPort {
		t.Fatalf("port = %s", p)
	}
	for text, want := range map[string]string{"8090\n": "8090", " \n": defaultPort, "http": defaultPort, "99999": defaultPort, "0": defaultPort} {
		os.WriteFile(portFile(dir), []byte(text), 0o644)
		if p := configuredPort("", dir); p != want {
			t.Errorf("%q: port = %s, want %s", text, p, want)
		}
	}
	if p := configuredPort("127.0.0.1:9000", dir); p != "9000" {
		t.Errorf("-listen: port = %s", p)
	}
}

// Another program on the port: the service takes the next free one, once,
// and stays there.
func TestOpenPortMovesWhenTaken(t *testing.T) {
	dir := t.TempDir()
	quiet := log.New(io.Discard, "", 0)
	other, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	taken := strconv.Itoa(other.Addr().(*net.TCPAddr).Port)
	os.WriteFile(portFile(dir), []byte(taken+"\n"), 0o644)
	old := portPatience
	portPatience = 1
	defer func() { portPatience = old }()

	l, port, err := openPort("", dir, quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if port == taken || !strings.HasSuffix(l.Addr().String(), ":"+port) {
		t.Fatalf("port = %s on %s", port, l.Addr())
	}
	if p := configuredPort("", dir); p != port {
		t.Fatalf("not kept: %s", p)
	}
	// Asked for by hand, there is no other.
	if l, _, err := openPort(":"+taken, dir, quiet); err == nil {
		l.Close()
		t.Error("-listen moved to another port")
	}
}

func TestKeepCrash(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	t.Cleanup(func() { debug.SetCrashOutput(nil, debug.CrashOptions{}) }) // lets go of the file
	var out strings.Builder
	keepCrash(dir, log.New(&out, "", 0))
	if out.Len() != 0 {
		t.Fatalf("first start: %q", out.String())
	}
	os.WriteFile(filepath.Join(dir, "last-crash.log"), []byte("panic: x"), 0o600)
	keepCrash(dir, log.New(&out, "", 0))
	if !strings.Contains(out.String(), "crashed before") {
		t.Fatalf("after a crash: %q", out.String())
	}
}
