package enigma

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"buketmatik/internal/i18n"
)

// WebIf talks to the web server of the receiver's image. On the receiver
// itself that is http://127.0.0.1. Most images have OpenWebif, whose /api/
// answers JSON; DreamOS and some older images have the classic WebInterface,
// which only knows the /web/ paths and answers XML (webinterface.go). Every
// call tries OpenWebif first and remembers which of the two is there.
type WebIf struct {
	BaseURL  string
	User     string
	Password string
}

func (w WebIf) Enabled() bool { return strings.TrimSpace(w.BaseURL) != "" }

// userAgent stays the same for every request: the classic WebInterface ties
// its session to it.
const userAgent = "BuketMatik"

func (w WebIf) get(ctx context.Context, path string, q url.Values, timeout time.Duration, out any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	resp, err := w.do(ctx, http.MethodGet, path, q)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return refused(resp)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			return apiMissing{err} // a web page instead of JSON: not OpenWebif
		}
		return err
	}
	return nil
}

// do sends one request: the values go into the address of a GET and into
// the body of a POST. The caller closes the body.
func (w WebIf) do(ctx context.Context, method, path string, q url.Values) (*http.Response, error) {
	if !w.Enabled() {
		return nil, i18n.Error("The OpenWebif address is not set in the settings")
	}
	u := strings.TrimRight(w.BaseURL, "/") + path
	form := q.Encode()
	if method == http.MethodGet && form != "" {
		u += "?" + form
	}
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if method == http.MethodPost {
		req, err = http.NewRequestWithContext(ctx, method, u, strings.NewReader(form))
	}
	if err != nil {
		return nil, err
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("User-Agent", userAgent)
	if w.User != "" {
		req.SetBasicAuth(w.User, w.Password)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("No connection to the receiver: %w"), err)
	}
	return resp, nil
}

func refused(resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return i18n.Error("OpenWebif requires a username and password — enter them in the settings")
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return apiMissing{errors.New(i18n.T("OpenWebif answered: %s", resp.Status))}
	}
	return errors.New(i18n.T("OpenWebif answered: %s", resp.Status))
}

// apiMissing marks an answer showing that the web server on the receiver has
// no such page: images with the classic Enigma2 WebInterface (DreamOS, older
// images) only know the /web/ paths, not OpenWebif's /api/.
type apiMissing struct{ err error }

func (e apiMissing) Error() string { return e.err.Error() }
func (e apiMissing) Unwrap() error { return e.err }

type result struct {
	Result  bool   `json:"result"`
	Message string `json:"message"`
}

func (r result) err(what string) error {
	if r.Result {
		return nil
	}
	if r.Message == "" {
		r.Message = i18n.T("unknown error")
	}
	return fmt.Errorf("%s: %s", what, r.Message)
}

// either runs a call through OpenWebif, or through the classic WebInterface
// when the server has no /api/. Any other answer of OpenWebif is final: the
// /web/ paths would only ask the same server again.
func (w WebIf) either(api, classic func() error) error {
	m := w.mode()
	if m.isClassic() {
		return classic()
	}
	err := api()
	if !errors.As(err, new(apiMissing)) {
		return err
	}
	if classicErr := classic(); classicErr != nil {
		return classicErr
	}
	m.setClassic() // it answered: do not ask for /api/ every time
	return nil
}

// ReloadBouquets makes Enigma2 re-read userbouquets without restarting.
func (w WebIf) ReloadBouquets(ctx context.Context) error {
	failed := i18n.T("The receiver did not reload the lists")
	mode := url.Values{"mode": {"2"}} // 2 = the bouquets
	return w.either(func() error {
		var r result
		if err := w.get(ctx, "/api/servicelistreload", mode, 30*time.Second, &r); err != nil {
			return err
		}
		return r.err(failed)
	}, func() error {
		return w.classicCommand(ctx, "/web/servicelistreload", mode, 30*time.Second, failed)
	})
}

type NamedService struct {
	Reference string `json:"servicereference"`
	Name      string `json:"servicename"`
}

// Services resolves DVB names which are often stored only in lamedb, not in
// the bouquet file. Failure is non-fatal for the file editor.
func (w WebIf) Services(ctx context.Context, filename string) ([]NamedService, error) {
	var out []NamedService
	ref := fmt.Sprintf(`1:7:1:0:0:0:0:0:0:0:FROM BOUQUET "%s" ORDER BY bouquet`, filename)
	err := w.either(func() error {
		var raw struct {
			Services []NamedService `json:"services"`
		}
		err := w.get(ctx, "/api/getservices", url.Values{"sRef": {ref}}, 5*time.Second, &raw)
		out = raw.Services
		return err
	}, func() (err error) {
		out, err = w.classicServices(ctx, ref)
		return err
	})
	return out, err
}

type BoxStatus struct {
	Standby   bool   `json:"standby"`
	Recording bool   `json:"recording"`
	Current   string `json:"current"`
}

func truth(v any) bool { return strings.EqualFold(strings.TrimSpace(fmt.Sprint(v)), "true") }

func (w WebIf) Status(ctx context.Context) (BoxStatus, error) {
	var st BoxStatus
	err := w.either(func() error {
		var raw struct {
			InStandby   any    `json:"inStandby"`
			IsRecording any    `json:"isRecording"`
			CurrentName string `json:"currservice_name"`
		}
		if err := w.get(ctx, "/api/statusinfo", nil, 5*time.Second, &raw); err != nil {
			return err
		}
		st = BoxStatus{Standby: truth(raw.InStandby), Recording: truth(raw.IsRecording), Current: raw.CurrentName}
		return nil
	}, func() (err error) {
		st, err = w.classicStatus(ctx)
		return err
	})
	return st, err
}

// Zap switches the TV to ref, waking the receiver from standby first.
func (w WebIf) Zap(ctx context.Context, ref string) error {
	failed := i18n.T("Could not switch to the channel")
	st, statusErr := w.Status(ctx)
	return w.either(func() error {
		var r result
		if statusErr == nil && st.Standby {
			_ = w.get(ctx, "/api/powerstate", url.Values{"newstate": {"4"}}, 10*time.Second, &r)
		}
		r = result{}
		if err := w.get(ctx, "/api/zap", url.Values{"sRef": {ref}}, 15*time.Second, &r); err != nil {
			return err
		}
		return r.err(failed)
	}, func() error {
		if statusErr == nil && st.Standby {
			w.classicWake(ctx)
		}
		return w.classicCommand(ctx, "/web/zap", url.Values{"sRef": {ref}}, 15*time.Second, failed)
	})
}

// RestartGUI restarts Enigma2, not the receiver. Enigma2 asks on the TV
// first when a recording runs or is about to start.
func (w WebIf) RestartGUI(ctx context.Context) error {
	state := url.Values{"newstate": {"3"}}
	err := w.either(func() error {
		var r struct {
			Result any `json:"result"`
		}
		err := w.get(ctx, "/api/powerstate", state, 15*time.Second, &r)
		if err != nil {
			return err
		}
		if !truth(r.Result) {
			return i18n.Error("The receiver refused to restart its interface")
		}
		return nil
	}, func() error {
		var raw struct{}
		return w.classic(ctx, "/web/powerstate", state, 15*time.Second, &raw)
	})
	// Enigma2 may be gone before the answer is written.
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) {
		return nil
	}
	return err
}

// ReloadPlugins makes Enigma2 look for new plugins, so a freshly installed
// one is there without restarting the interface.
func (w WebIf) ReloadPlugins(ctx context.Context) error {
	failed := i18n.T("The receiver did not reload the plugins")
	return w.either(func() error {
		var r result
		if err := w.get(ctx, "/api/pluginlistread", nil, 60*time.Second, &r); err != nil {
			return err
		}
		return r.err(failed)
	}, func() error {
		return w.classicCommand(ctx, "/web/pluginlistread", nil, 60*time.Second, failed)
	})
}

// Message shows a text on the TV for some seconds.
func (w WebIf) Message(ctx context.Context, text string, seconds int) error {
	failed := i18n.T("The receiver did not show the message")
	q := url.Values{"text": {text}, "type": {"1"}, "timeout": {fmt.Sprint(seconds)}}
	return w.either(func() error {
		var r result
		if err := w.get(ctx, "/api/message", q, 10*time.Second, &r); err != nil {
			return err
		}
		return r.err(failed)
	}, func() error {
		return w.classicCommand(ctx, "/web/message", q, 10*time.Second, failed)
	})
}

// Kind tells the interface how the receiver is reached: "openwebif",
// "webinterface", or "" when neither answers.
func (w WebIf) Kind(ctx context.Context) string {
	if !w.Enabled() {
		return ""
	}
	if _, err := w.Status(ctx); err != nil {
		return ""
	}
	return w.LastKind()
}

// LastKind is Kind as the last successful call found it.
func (w WebIf) LastKind() string {
	if w.mode().isClassic() {
		return "webinterface"
	}
	return "openwebif"
}
