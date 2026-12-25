package main

import (
	"errors"
	"syscall"
)

// portTaken: Winsock has its own numbers (development only).
func portTaken(err error) bool {
	const wsaeaddrinuse, wsaeacces = syscall.Errno(10048), syscall.Errno(10013)
	return errors.Is(err, wsaeaddrinuse) || errors.Is(err, wsaeacces)
}
