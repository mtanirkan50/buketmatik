//go:build !linux

package box

import (
	"errors"
	"os/exec"
	"time"
)

// The receiver runs Linux; these keep the service building on a developer's
// computer.

var errNotReceiver = errors.New("only on a receiver")

// Disk pretends there is room, so development and tests can write.
func Disk(string) (Space, error) { return Space{Total: 64 << 30, Free: 32 << 30}, nil }

func Reexec() error { return errNotReceiver }

func Detach(*exec.Cmd) {}

func SetClock(time.Time) error { return errNotReceiver }

func PreferAsVictim(int) error { return errNotReceiver }

func LowerPriority(int) {}

func StoppedWithUnit() bool { return false }
