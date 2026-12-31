//go:build !windows

package main

import "syscall"

func mt5ProcAttr() *syscall.SysProcAttr { return nil }

func killProcessTree(int) {}

func discoverMT5Terminals() []mt5Terminal { return nil }
