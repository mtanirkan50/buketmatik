package app

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"buketmatik/internal/box"
	"buketmatik/internal/i18n"
	"buketmatik/internal/redact"
)

// Job is something the image's package manager does for the web interface.
type Job struct {
	Item   string    `json:"item"`
	State  string    `json:"state"` // running, done, failed
	Error  string    `json:"error,omitempty"`
	Output []string  `json:"output"` // its last lines
	Start  time.Time `json:"start"`
}

type jobRunner struct {
	mu   sync.Mutex
	job  *Job
	file string // output of the running commands
}

var ErrBusy = i18n.Error("Another installation is still running")

// start runs fn in the background unless a job runs already. fn gets a
// function that runs one command and returns its output.
func (j *jobRunner) start(item string, fn func(run func(args ...string) (string, error)) error) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.job != nil && j.job.State == "running" {
		return ErrBusy
	}
	f, err := os.CreateTemp("", "buketmatik-job-*.log")
	if err != nil {
		return err
	}
	job := &Job{Item: item, State: "running", Start: time.Now()}
	j.job, j.file = job, f.Name()
	go func() {
		err := fn(func(args ...string) (string, error) { return runCommand(f, args...) })
		f.Close()
		out := tail(f.Name(), 40)
		os.Remove(f.Name())
		j.mu.Lock()
		defer j.mu.Unlock()
		job.Output, job.State, j.file = out, "done", ""
		if err != nil {
			job.State, job.Error = "failed", err.Error()
		}
	}()
	return nil
}

// runCommand writes to a file, not to a pipe: should the service be
// restarted meanwhile, the package manager still finishes its work. Tests
// replace it.
var runCommand = func(f *os.File, args ...string) (string, error) {
	start, _ := f.Seek(0, 2)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive",
		"PATH=/usr/local/sbin:/usr/local/bin:/sbin:/bin:/usr/sbin:/usr/bin")
	cmd.Stdout, cmd.Stderr = f, f
	box.Detach(cmd)
	err := cmd.Run()
	out, _ := os.ReadFile(f.Name())
	if int64(len(out)) > start {
		out = out[start:]
	} else {
		out = nil
	}
	return string(out), err
}

func tail(file string, n int) []string {
	data, err := os.ReadFile(file)
	if err != nil {
		return []string{}
	}
	lines := strings.Split(strings.TrimSpace(redact.Text(string(bytes.ReplaceAll(data, []byte("\r"), []byte("\n"))))), "\n")
	return lines[max(0, len(lines)-n):]
}

// view is the current or last job, nil when there was none.
func (j *jobRunner) view() *Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.job == nil {
		return nil
	}
	v := *j.job
	if v.State == "running" {
		v.Output = tail(j.file, 40)
	}
	if v.Output == nil {
		v.Output = []string{}
	}
	return &v
}
