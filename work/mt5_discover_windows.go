//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func mt5ProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
}

// killProcessTree terminates pid and any child python interpreter spawned by a
// uv/venv launcher stub on Windows so port 8765 is released immediately.
func killProcessTree(pid int) {
	if pid <= 0 {
		return
	}
	cmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
	cmd.SysProcAttr = mt5ProcAttr()
	_ = cmd.Run()
}

func discoverMT5Terminals() []mt5Terminal {
	seen := map[string]*mt5Terminal{}
	add := func(p string, running bool) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		key := strings.ToLower(p)
		if cur, ok := seen[key]; ok {
			if running {
				cur.Running = true
			}
			return
		}
		name := filepath.Base(filepath.Dir(p))
		if name == "" || name == "." || name == `\` {
			name = "MetaTrader 5"
		}
		seen[key] = &mt5Terminal{Path: p, Name: name, Running: running}
	}

	// 1. Live running terminal64.exe processes (instant Win32 snapshot).
	if snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0); err == nil {
		var pe windows.ProcessEntry32
		pe.Size = uint32(unsafe.Sizeof(pe))
		for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
			exe := windows.UTF16ToString(pe.ExeFile[:])
			if !strings.EqualFold(exe, "terminal64.exe") {
				continue
			}
			if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pe.ProcessID); err == nil {
				buf := make([]uint16, 1024)
				size := uint32(len(buf))
				if windows.QueryFullProcessImageName(h, 0, &buf[0], &size) == nil && size > 0 {
					add(windows.UTF16ToString(buf[:size]), true)
				}
				_ = windows.CloseHandle(h)
			}
		}
		_ = windows.CloseHandle(snap)
	}

	// 2. Installed MT5 terminals in standard folders (Program Files, LocalAppData).
	var roots []string
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if dir := os.Getenv(env); dir != "" {
			roots = append(roots, dir)
		}
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		roots = append(roots, filepath.Join(local, "Programs"))
	}
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			cand := filepath.Join(root, e.Name(), "terminal64.exe")
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				add(cand, false)
			}
		}
	}

	out := make([]mt5Terminal, 0, len(seen))
	for _, t := range seen {
		out = append(out, *t)
	}
	slices.SortFunc(out, func(a, b mt5Terminal) int {
		if a.Running != b.Running {
			if a.Running {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}
