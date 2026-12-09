//go:build unix

package main

import (
	"os"
	"syscall"
)

// reexec replaces the process with itself, started with env and args, so
// the variables a profile dropped are gone from the process image too:
// os.Unsetenv only changes Go's copy, and /proc/<pid>/environ would still
// show the passwords of the other systems.
func reexec(args, env []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return syscall.Exec(exe, args, env)
}
