//go:build !unix

package main

// reexec is not needed where os.Unsetenv changes the process's own
// environment block (Windows): the dropped variables are already gone.
func reexec(args, env []string) error { return nil }
