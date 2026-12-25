package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"buketmatik/internal/box"
)

// The installation outlives the service: the package's scripts stop the old
// one and start the new one. So a copy of the running program does it, in
// its own session, from a temporary folder. When the new version does not
// answer, the copy puts itself back in place: the receiver is never left
// without a working service.

// Plan is everything the copy needs to know.
type Plan struct {
	Package string   `json:"package"` // the checked package file
	Install []string `json:"install"` // command line of the package manager
	// Again installs a version that the package manager knows already, see
	// InstallCommands.
	Again   []string `json:"again,omitempty"`
	From    string   `json:"from"`
	To      string   `json:"to"`
	Summary string   `json:"summary"` // http://127.0.0.1:<port>/api/summary
	Status  string   `json:"status"`  // file that tells how it went
	Binary  string   `json:"binary"`  // /usr/bin/buketmatik
	Init    string   `json:"init"`    // /etc/init.d/buketmatik
	Dir     string   `json:"dir"`     // temporary folder, removed at the end
}

// Status is shown in the web interface; it survives the change of service.
type Status struct {
	State string    `json:"state"` // downloading, installing, done, failed
	From  string    `json:"from,omitempty"`
	To    string    `json:"to,omitempty"`
	Error string    `json:"error,omitempty"`
	At    time.Time `json:"at"`
	// Percent of the download.
	Percent int `json:"percent,omitempty"`
}

func WriteStatus(file string, s Status) error {
	s.At = time.Now()
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.WriteFile(file+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(file+".tmp", file)
}

func ReadStatus(file string) (Status, bool) {
	var s Status
	data, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(data, &s) != nil {
		return Status{}, false
	}
	return s, true
}

// InstallCommands are how the image installs a package file, and how it does
// when its database names that version already: one that did not start and
// had to make room for the version before. opkg wants force for that. With
// it, old opkg versions remove the installed package first, lists and logos
// included, and leave nothing when they cannot install the new one: so only
// then.
func InstallCommands(manager, file string) (install, again []string) {
	if manager == "dpkg" {
		return []string{"dpkg", "-i", file}, nil
	}
	return []string{"opkg", "install", file}, []string{"opkg", "install", "--force-reinstall", file}
}

// Start copies the running program to the plan's folder and lets it carry
// out the plan on its own.
func Start(p Plan) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	helper := filepath.Join(p.Dir, "updater")
	if err := copyExecutable(self, helper); err != nil {
		return err
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	planFile := filepath.Join(p.Dir, "plan.json")
	if err := os.WriteFile(planFile, data, 0o600); err != nil {
		return err
	}
	// A file, not a pipe: whoever writes to a pipe of a service that is gone
	// is ended by the kernel, in the middle of the installation.
	out, err := os.OpenFile(filepath.Join(p.Dir, "update.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	args := []string{helper, "-apply-update", planFile}
	if box.StoppedWithUnit() {
		// This systemd unit would take the helper down with the service.
		run, err := exec.LookPath("systemd-run")
		if err != nil {
			return errors.New("this version was started in a way that cannot update itself; please run the installer once")
		}
		args = append([]string{run, "--unit=buketmatik-update"}, args...)
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdout, cmd.Stderr = out, out
	cmd.Dir = "/"
	box.Detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func copyExecutable(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to+".new", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(to+".new", 0o755)
	}
	if err == nil {
		err = os.Rename(to+".new", to)
	}
	if err != nil {
		os.Remove(to + ".new")
	}
	return err
}

// Applier carries out a plan; tests replace the commands and the waiting.
type Applier struct {
	Log   *log.Logger
	Run   func(name string, args ...string) (string, error)
	Sleep func(time.Duration)
	Self  string // the program to put back
	// Tries to install while the package manager is busy, and seconds to
	// wait for the service.
	Tries, Wait int
	Copy        func(from, to string) error // nil: copyExecutable
}

func NewApplier(l *log.Logger) (*Applier, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return &Applier{Log: l, Sleep: time.Sleep, Self: self, Tries: 20, Wait: 90, Run: func(name string, args ...string) (string, error) {
		cmd := exec.Command(name, args...)
		cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive",
			"PATH=/usr/local/sbin:/usr/local/bin:/sbin:/bin:/usr/sbin:/usr/bin")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}}, nil
}

// busy: another package installation runs, for example from the menu.
var busy = regexp.MustCompile(`(?i)could not lock|obtain administrative lock|resource temporarily unavailable|is locked by another|frontend lock`)

// Busy reports whether a package manager's output says that it is in use.
func Busy(output string) bool { return busy.MatchString(output) }

// LoadPlan reads the file Start wrote.
func LoadPlan(file string) (Plan, error) {
	var p Plan
	data, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(data, &p)
	}
	if err == nil && (len(p.Install) == 0 || p.Status == "" || p.Binary == "") {
		err = errors.New("incomplete plan")
	}
	return p, err
}

// Apply installs the package and makes sure a service answers afterwards.
func (a *Applier) Apply(p Plan) error {
	st := Status{State: "installing", From: p.From, To: p.To}
	a.status(p, st)
	before, _ := os.Stat(p.Binary)
	out, err := a.install(p.Install)
	// Without force old opkg versions do nothing for a version they know, and
	// current ones refuse its file.
	if len(p.Again) > 0 && unchanged(before, p.Binary) && (err == nil || strings.Contains(out, "matches the installed version")) {
		out, err = a.install(p.Again)
	}
	// Which version answers is what counts: opkg also ends with an error when
	// another package has a problem.
	wait := a.Wait
	if err != nil {
		wait = a.Wait / 3
	}
	if !(err != nil && Busy(out)) && a.answers(p.Summary, p.To, wait) {
		a.Log.Printf("version %s runs", p.To)
		st.State = "done"
		a.status(p, st)
		a.clean(p)
		return nil
	}
	switch {
	case err != nil && Busy(out):
		err = errors.New("another installation is running on the receiver; try again later")
	case err != nil:
		err = fmt.Errorf("the package manager reports: %s", lastLine(out, err))
	default:
		err = fmt.Errorf("version %s did not start", p.To)
	}
	a.Log.Printf("%v", err)
	keep := false
	if !a.answers(p.Summary, p.From, a.Wait) {
		a.Log.Printf("putting version %s back", p.From)
		if back := a.putBack(p); back != nil {
			a.Log.Printf("%v", back)
			keep = true // the only copy left
		}
		if out, back := a.Run(p.Init, "restart"); back != nil {
			a.Log.Printf("%s %v", strings.TrimSpace(out), back)
		}
		if a.answers(p.Summary, p.From, a.Wait) {
			err = fmt.Errorf("%w; version %s runs again", err, p.From)
		}
	}
	st.State, st.Error = "failed", err.Error()
	a.status(p, st)
	if !keep {
		a.clean(p)
	}
	return err
}

// install runs the package manager, and again while it is in use.
func (a *Applier) install(command []string) (string, error) {
	for try := 1; ; try++ {
		a.Log.Printf("installing: %s", strings.Join(command, " "))
		out, err := a.Run(command[0], command[1:]...)
		a.Log.Printf("%s", strings.TrimSpace(out))
		if err == nil || !Busy(out) || try >= a.Tries {
			return out, err
		}
		a.Log.Printf("the package manager is busy, trying again")
		a.Sleep(15 * time.Second)
	}
}

// unchanged tells that the program is still the one from before.
func unchanged(before os.FileInfo, file string) bool {
	now, err := os.Stat(file)
	if before == nil || err != nil {
		return before == nil && err != nil
	}
	return os.SameFile(before, now) && now.Size() == before.Size() && now.ModTime().Equal(before.ModTime())
}

// putBack replaces the new program with the running copy of the old one. A
// flash that is almost full has room for one of them only.
func (a *Applier) putBack(p Plan) error {
	put := a.Copy
	if put == nil {
		put = copyExecutable
	}
	err := put(a.Self, p.Binary)
	if err == nil {
		return nil
	}
	a.Log.Printf("%v; making room", err)
	a.Run(p.Init, "stop") // a program in use keeps its room
	os.Remove(p.Binary)
	return put(a.Self, p.Binary)
}

func (a *Applier) status(p Plan, s Status) {
	if err := WriteStatus(p.Status, s); err != nil {
		a.Log.Printf("%v", err)
	}
}

// clean removes the package and the copy; the log stays for the web
// interface's diagnostics until the next update.
func (a *Applier) clean(p Plan) {
	for _, name := range []string{p.Package, filepath.Join(p.Dir, "updater"), filepath.Join(p.Dir, "plan.json")} {
		if filepath.Dir(name) == filepath.Clean(p.Dir) {
			os.Remove(name)
		}
	}
}

func lastLine(out string, err error) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if l := strings.TrimSpace(lines[len(lines)-1]); l != "" {
		return strings.TrimPrefix(l, " * ")
	}
	return err.Error()
}

// answers waits until the service of the given version answers, for so many
// seconds.
func (a *Applier) answers(url, version string, wait int) bool {
	c := &http.Client{Timeout: 5 * time.Second}
	for i := 0; i < max(wait, 1); i++ {
		if RunningVersion(context.Background(), c, url) == version {
			return true
		}
		a.Sleep(time.Second)
	}
	return false
}

// RunningVersion asks the service on this receiver which version it is.
func RunningVersion(ctx context.Context, c *http.Client, url string) string {
	version, _ := Running(ctx, c, url)
	return version
}

// Running asks the service on this receiver which version it is and where
// other devices find its web interface; both are empty without an answer.
func Running(ctx context.Context, c *http.Client, url string) (version, address string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", ""
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", ""
	}
	defer resp.Body.Close()
	var s struct {
		Version string `json:"version"`
		URL     string `json:"url"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&s) != nil {
		return "", ""
	}
	return s.Version, s.URL
}
