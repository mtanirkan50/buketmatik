package fetch

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Errors name the server and not the login in the rest of the address, and
// they still tell that the network was the problem (app.networkTrouble).
func TestErrorsHoldNoLogins(t *testing.T) {
	for _, address := range []string{
		"http://127.0.0.1:1/playlist/anna/hunter22/m3u_plus?output=ts",
		"http://127.0.0.1:1/get.php?username=anna&password=hunter22",
		"http://127.0.0.1:1/anna\x7f/hunter22",
	} {
		_, err := Open(context.Background(), Options{Timeout: 5 * time.Second}, address)
		if err == nil {
			t.Fatalf("%q opened", address)
		}
		if text := err.Error(); strings.Contains(text, "anna") || strings.Contains(text, "hunter22") {
			t.Errorf("%q tells the login", text)
		}
		var asked *url.Error
		if !errors.As(err, &asked) {
			t.Errorf("%v: does not look like network trouble", err)
		}
	}
}
