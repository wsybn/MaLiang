//go:build unix

package main

import "syscall"

// Only the watcher receives the terminal's interrupt. It forwards each shutdown
// stage once, so one Ctrl-C cannot cancel a generation that is still draining.
var serverProcessAttrs = &syscall.SysProcAttr{Setpgid: true}
