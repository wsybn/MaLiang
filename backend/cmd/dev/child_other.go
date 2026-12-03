//go:build !unix

package main

import "syscall"

var serverProcessAttrs *syscall.SysProcAttr
