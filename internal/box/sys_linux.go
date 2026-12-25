package box

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Disk is the size and free space of the file system dir is on.
func Disk(dir string) (Space, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return Space{}, err
	}
	size := int64(st.Bsize)
	return Space{Total: int64(st.Blocks) * size, Free: int64(st.Bavail) * size}, nil
}

// Reexec replaces this process with a fresh start of the same program: same
// process id, so the init script's pid file and systemd stay right on every
// image. It only returns when that failed.
func Reexec() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// An update replaced the file while this process ran: Linux then calls
	// it "… (deleted)", and the new one is at the old place.
	if n := len(exe) - len(" (deleted)"); n > 0 && exe[n:] == " (deleted)" {
		exe = exe[:n]
	}
	if st, err := os.Stat(exe); err != nil {
		return err
	} else if st.Mode()&0o111 == 0 {
		return errors.New(exe + " is not executable")
	}
	return syscall.Exec(exe, append([]string{exe}, os.Args[1:]...), os.Environ())
}

// Detach makes cmd survive this process: its own session, no terminal.
func Detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// SetClock sets the receiver's clock.
func SetClock(t time.Time) error {
	tv := syscall.NsecToTimeval(t.UnixNano())
	return syscall.Settimeofday(&tv)
}

// PreferAsVictim tells the kernel to end this process first when the
// receiver runs out of memory, instead of Enigma2 with a recording in it.
func PreferAsVictim(score int) error {
	return os.WriteFile("/proc/self/oom_score_adj", []byte(strconv.Itoa(score)), 0o644)
}

// LowerPriority makes this process give way to Enigma2 and the stream
// player, whoever started it. Linux keeps the value per thread, and a new
// thread takes over the one of the thread that starts it: a second round
// for those started meanwhile.
func LowerPriority(nice int) {
	for round := 0; round < 2; round++ {
		tasks, _ := os.ReadDir("/proc/self/task")
		for _, t := range tasks {
			id, err := strconv.Atoi(t.Name())
			if err != nil {
				continue
			}
			// The kernel counts the other way round here: 20 is nice 0.
			if now, err := syscall.Getpriority(syscall.PRIO_PROCESS, id); err == nil && 20-now < nice {
				syscall.Setpriority(syscall.PRIO_PROCESS, id, nice)
			}
		}
	}
}

// StoppedWithUnit: systemd would end this process's children together with
// the service (KillMode=control-group, its default; the package's unit says
// "process").
func StoppedWithUnit() bool {
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return false
	}
	out, err := exec.Command("systemctl", "show", "-p", "KillMode", "buketmatik.service").Output()
	return err == nil && !strings.Contains(string(out), "KillMode=process")
}
