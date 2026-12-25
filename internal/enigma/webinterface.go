package enigma

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"buketmatik/internal/i18n"
)

// The classic Enigma2 WebInterface: DreamOS and some older images. DreamOS
// wants a session id with every /web/ request (412 without it, handed out by
// /web/session for this address and User-Agent) and refuses commands sent as
// GET with arguments (405), so everything goes there as POST.

// webMode remembers what kind of web server an address has.
type webMode struct {
	mu      sync.Mutex
	until   time.Time // classic until then; asked for /api/ again afterwards
	session string
}

var webModes sync.Map // base address -> *webMode

const classicFor = 10 * time.Minute // OpenWebif may be installed meanwhile

func (w WebIf) mode() *webMode {
	m, _ := webModes.LoadOrStore(w.BaseURL, &webMode{})
	return m.(*webMode)
}

func (m *webMode) isClassic() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return time.Now().Before(m.until)
}

func (m *webMode) setClassic() {
	m.mu.Lock()
	m.until = time.Now().Add(classicFor)
	m.mu.Unlock()
}

func (m *webMode) getSession() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.session
}

func (m *webMode) setSession(id string) {
	m.mu.Lock()
	m.session = id
	m.mu.Unlock()
}

// classic sends one request and decodes the XML answer into out.
func (w WebIf) classic(ctx context.Context, path string, form url.Values, timeout time.Duration, out any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	m := w.mode()
	method := http.MethodPost
	for try := 0; ; try++ {
		q := url.Values{}
		for k, v := range form {
			q[k] = v
		}
		if id := m.getSession(); id != "" {
			q.Set("sessionid", id)
		}
		resp, err := w.do(ctx, method, path, q)
		if err != nil {
			return err
		}
		status := resp.StatusCode
		if status == http.StatusOK {
			err := xml.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
			resp.Body.Close()
			return err
		}
		err = refused(resp)
		resp.Body.Close()
		switch {
		case status == http.StatusPreconditionFailed && try < 3:
			if err := w.newSession(ctx); err != nil {
				return err
			}
		case (status == http.StatusMethodNotAllowed || status == http.StatusNotImplemented) && method == http.MethodPost:
			method = http.MethodGet // an old server that never heard of POST
		default:
			return err
		}
	}
}

func (w WebIf) newSession(ctx context.Context) error {
	resp, err := w.do(ctx, http.MethodPost, "/web/session", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return refused(resp)
	}
	var id struct {
		ID string `xml:",chardata"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&id); err != nil {
		return err
	}
	if id.ID = strings.TrimSpace(id.ID); id.ID == "" {
		return errors.New(i18n.T("OpenWebif answered: %s", "no session id"))
	}
	w.mode().setSession(id.ID)
	return nil
}

// classicCommand sends a command that answers <e2simplexmlresult> with
// <e2state>True</e2state>.
func (w WebIf) classicCommand(ctx context.Context, path string, form url.Values, timeout time.Duration, failed string) error {
	var answer struct {
		State string `xml:"e2state"`
		Text  string `xml:"e2statetext"`
	}
	if err := w.classic(ctx, path, form, timeout, &answer); err != nil {
		return fmt.Errorf("%s: %w", failed, err)
	}
	if !truth(answer.State) {
		return result{Message: strings.TrimSpace(answer.Text)}.err(failed)
	}
	return nil
}

func (w WebIf) classicStatus(ctx context.Context) (BoxStatus, error) {
	var power struct {
		InStandby string `xml:"e2instandby"`
	}
	if err := w.classic(ctx, "/web/powerstate", nil, 5*time.Second, &power); err != nil {
		return BoxStatus{}, err
	}
	st := BoxStatus{Standby: truth(power.InStandby)}
	var now struct {
		Name string `xml:"e2service>e2servicename"`
	}
	if err := w.classic(ctx, "/web/getcurrent", nil, 5*time.Second, &now); err == nil && !strings.EqualFold(now.Name, "N/A") {
		st.Current = strings.TrimSpace(now.Name)
	}
	// Running recordings are timers in state 2.
	var timers struct {
		States []string `xml:"e2timer>e2state"`
	}
	if err := w.classic(ctx, "/web/timerlist", nil, 5*time.Second, &timers); err == nil {
		for _, s := range timers.States {
			if strings.TrimSpace(s) == "2" {
				st.Recording = true
			}
		}
	}
	return st, nil
}

// classicWake leaves standby: 4 wakes on DreamOS; images that do not know
// it only toggle (0).
func (w WebIf) classicWake(ctx context.Context) {
	var power struct {
		InStandby string `xml:"e2instandby"`
	}
	for _, state := range []string{"4", "0"} {
		_ = w.classic(ctx, "/web/powerstate", url.Values{"newstate": {state}}, 10*time.Second, &power)
		// Leaving standby takes a moment; toggling too early would send the
		// receiver straight back to sleep.
		for i := 0; i < 6; i++ {
			if err := w.classic(ctx, "/web/powerstate", nil, 5*time.Second, &power); err != nil || !truth(power.InStandby) {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wakePause):
			}
		}
	}
}

// wakePause is between two looks at the standby state; tests shorten it.
var wakePause = 500 * time.Millisecond

func (w WebIf) classicServices(ctx context.Context, ref string) ([]NamedService, error) {
	var list struct {
		Services []struct {
			Reference string `xml:"e2servicereference"`
			Name      string `xml:"e2servicename"`
		} `xml:"e2service"`
	}
	if err := w.classic(ctx, "/web/getservices", url.Values{"sRef": {ref}}, 10*time.Second, &list); err != nil {
		return nil, err
	}
	out := make([]NamedService, 0, len(list.Services))
	for _, s := range list.Services {
		out = append(out, NamedService{Reference: strings.TrimSpace(s.Reference), Name: strings.TrimSpace(s.Name)})
	}
	return out, nil
}
