//go:build !windows

package main

import (
	"errors"
	"syscall"
)

// portTaken: another program (or the service before this one) has the port.
func portTaken(err error) bool { return errors.Is(err, syscall.EADDRINUSE) }
