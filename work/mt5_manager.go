package main

import (
	"bytes"
	"cmp"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"candle/lang"
	"candle/market"
)

const defaultMT5Port = 8765

type mt5Terminal struct {
	Path    string
	Name    string
	Running bool
}

// mt5Manager handles local terminal discovery and the optional managed
// mt5_bridge.py child process. Only the main thread touches its public fields
// except proc/mu which guard process termination from shutdown.
type mt5Manager struct {
	mu         sync.Mutex
	cmd        *exec.Cmd
	done       chan struct{}
	stopping   bool
	ownedPath  string
	ownedPort  int
	starting   bool
	gen        int
	loadGen    int
	status     market.MT5Status
	terminals  []mt5Terminal
	discoverFn func() []mt5Terminal // optional override for tests
}

func (a *application) mt5Port() int {
	if a.set.MT5Port >= 1024 && a.set.MT5Port <= 65535 {
		return a.set.MT5Port
	}
	return defaultMT5Port
}

func validateMT5PortInput(in string) (int, bool) {
	in = strings.TrimSpace(in)
	if in == "" {
		return defaultMT5Port, true
	}
	p, err := strconv.Atoi(in)
	return p, err == nil && p >= 1024 && p <= 65535
}

func (a *application) refreshMT5Terminals() {
	if a.mt5.discoverFn != nil {
		a.mt5.terminals = a.mt5.discoverFn()
		return
	}
	a.mt5.terminals = discoverMT5Terminals()
}

func (a *application) mt5OwnsBridge() bool {
	a.mt5.mu.Lock()
	defer a.mt5.mu.Unlock()
	return a.mt5.cmd != nil
}

// findMT5Bridge locates tools/mt5_bridge/mt5_bridge.py and a Python binary
// (preferring the bundled venv inside tools/mt5_bridge/.venv).
func findMT5Bridge() (pythonExe, scriptPath string, ok bool) {
	var bases []string
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		bases = append(bases, dir, filepath.Dir(dir))
	}
	if wd, err := os.Getwd(); err == nil {
		bases = append(bases, wd, filepath.Dir(wd))
	}
	for _, base := range bases {
		script := filepath.Join(base, "tools", "mt5_bridge", "mt5_bridge.py")
		if st, err := os.Stat(script); err != nil || st.IsDir() {
			continue
		}
		for _, cand := range []string{
			filepath.Join(base, "tools", "mt5_bridge", ".venv", "Scripts", "python.exe"),
			filepath.Join(base, "tools", "mt5_bridge", ".venv", "bin", "python"),
		} {
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				return cand, script, true
			}
		}
		for _, name := range []string{"python", "python3", "py"} {
			if p, err := exec.LookPath(name); err == nil {
				return p, script, true
			}
		}
	}
	return "", "", false
}

func (a *application) stopMT5Bridge() {
	a.mt5.mu.Lock()
	a.mt5.stopping = true
	cmd := a.mt5.cmd
	done := a.mt5.done
	a.mt5.cmd = nil
	a.mt5.done = nil
	a.mt5.ownedPath = ""
	a.mt5.ownedPort = 0
	a.mt5.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		killProcessTree(cmd.Process.Pid)
		_ = cmd.Process.Kill()
		if done != nil {
			select {
			case <-done:
			case <-time.After(2 * time.Second):
			}
		}
	}
}

func (a *application) mt5SamePath(p1, p2 string) bool {
	if p1 == "" || p2 == "" {
		return false
	}
	// /status returns the terminal directory on MT5, while settings hold terminal64.exe.
	norm := func(p string) string {
		p = strings.TrimSpace(p)
		if strings.HasSuffix(strings.ToLower(p), ".exe") {
			p = filepath.Dir(p)
		}
		return strings.ToLower(filepath.Clean(p))
	}
	return norm(p1) == norm(p2)
}

func (a *application) maybeAutoStartMT5() {
	if a.set.MT5NoAutoStart || a.spawn == nil {
		return
	}
	// Skip spawning a bridge during unit tests unless explicitly requested.
	if os.Getenv("TIKO_MT5_URL") != "" || os.Getenv("OPENBAR_MT5_URL") != "" {
		a.loadMT5()
		return
	}
	a.refreshMT5Terminals()
	// Start automatically if the user already has an MT5 symbol watched/open,
	// or if a MetaTrader 5 terminal is currently running on this PC.
	anyRunning := false
	for _, tm := range a.mt5.terminals {
		if tm.Running {
			anyRunning = true
			break
		}
	}
	if a.wantsMT5() || anyRunning {
		a.ensureMT5Bridge(false)
	}
}

func (a *application) restartMT5Bridge() {
	a.mt5List, a.mt5ByID = nil, nil
	a.mt5.status = market.MT5Status{}
	a.mt5Err = ""
	a.mt5Loading = false
	a.mt5.loadGen++
	market.ClearMT5TickModes()
	market.ClearMT5Specs()
	for sym := range a.quotes {
		if market.IsMT5(sym) {
			delete(a.quotes, sym)
		}
	}
	for sym := range a.infos {
		if market.IsMT5(sym) {
			delete(a.infos, sym)
		}
	}
	a.searchGen++
	a.ensureMT5Bridge(true)
}

func (a *application) ensureMT5Bridge(forceRestart bool) {
	if a.mt5.starting {
		return
	}
	feed := a.mt5Feed()
	termPath := strings.TrimSpace(a.set.MT5Path)
	port := a.mt5Port()
	a.mt5.gen++
	gen := a.mt5.gen
	a.mt5.starting = true
	a.mt5Err = ""
	a.publishUI()

	a.spawn(func() {
		defer func() {
			a.post(func() {
				if a.mt5.gen == gen {
					a.mt5.starting = false
					a.publishUI()
				}
			})
		}()

		probe := func(timeout time.Duration) (market.MT5Status, error) {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			return feed.Status(ctx)
		}

		// Check if a bridge is already answering on this port.
		if st, err := probe(1200 * time.Millisecond); err == nil {
			match := termPath == "" || a.mt5SamePath(termPath, st.Path)
			if !forceRestart && match {
				a.post(func() {
					if a.mt5.gen != gen {
						return
					}
					a.mt5.status = st
					a.mt5.starting = false
					a.loadMT5WithForce(true)
				})
				return
			}
			// If forceRestart and Tiko owns it, restart below. If external,
			// either it already matches or warn cleanly.
			if forceRestart && match && !a.mt5OwnsBridge() {
				a.post(func() {
					if a.mt5.gen != gen {
						return
					}
					a.mt5.status = st
					a.mt5.starting = false
					a.loadMT5WithForce(true)
				})
				return
			}
			if !match && !a.mt5OwnsBridge() {
				// Still tell the user which terminal currently owns the port.
				who := cmp.Or(st.Company, st.Name, st.Path)
				a.post(func() {
					if a.mt5.gen != gen {
						return
					}
					a.mt5Err = lang.F("Port %d is already used by another MT5 bridge (%s); choose another port or stop it first", port, who)
				})
				return
			}
		}

		// Only spawn when explicitly requested or auto-start is allowed.
		if !forceRestart && a.set.MT5NoAutoStart {
			a.post(func() {
				if a.mt5.gen == gen {
					a.mt5.starting = false
					a.loadMT5WithForce(true)
				}
			})
			return
		}

		// External URL override: don't try to spawn a local bridge.
		if os.Getenv("TIKO_MT5_URL") != "" || os.Getenv("OPENBAR_MT5_URL") != "" {
			a.post(func() {
				if a.mt5.gen == gen {
					a.mt5.starting = false
					a.loadMT5WithForce(true)
				}
			})
			return
		}

		a.stopMT5Bridge()
		a.mt5.mu.Lock()
		a.mt5.stopping = false
		a.mt5.mu.Unlock()
		py, script, ok := findMT5Bridge()
		if !ok {
			a.post(func() {
				if a.mt5.gen == gen {
					a.mt5Err = lang.T("Could not find tools/mt5_bridge/mt5_bridge.py or Python")
				}
			})
			return
		}

		args := []string{"-u", script, "--port", strconv.Itoa(port)}
		if termPath != "" {
			args = append(args, "--terminal", termPath)
		}
		cmd := exec.Command(py, args...)
		cmd.SysProcAttr = mt5ProcAttr()
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Start(); err != nil {
			a.post(func() {
				if a.mt5.gen == gen {
					a.mt5Err = lang.F("Failed to start MT5 bridge: %s", err.Error())
				}
			})
			return
		}
		exited := make(chan error, 1)
		done := make(chan struct{})
		a.mt5.mu.Lock()
		aborted := a.mt5.stopping || a.lifecycleCtx().Err() != nil
		if !aborted {
			a.mt5.cmd = cmd
			a.mt5.done = done
			a.mt5.ownedPath = termPath
			a.mt5.ownedPort = port
		}
		a.mt5.mu.Unlock()
		go func() {
			exited <- cmd.Wait()
			close(done)
		}()
		if aborted {
			killProcessTree(cmd.Process.Pid)
			_ = cmd.Process.Kill()
			<-done
			return
		}

		deadline := time.Now().Add(18 * time.Second)
		for time.Now().Before(deadline) {
			if a.lifecycleCtx().Err() != nil {
				a.stopMT5Bridge()
				return
			}
			select {
			case err := <-exited:
				a.mt5.mu.Lock()
				if a.mt5.cmd == cmd {
					a.mt5.cmd = nil
					a.mt5.done = nil
				}
				a.mt5.mu.Unlock()
				msg := strings.TrimSpace(stderr.String())
				if msg == "" && err != nil {
					msg = err.Error()
				}
				if lines := strings.Split(msg, "\n"); len(lines) > 0 {
					msg = strings.TrimSpace(lines[0])
				}
				if msg == "" {
					msg = lang.T("Open your MetaTrader 5 terminal and sign in, then click Start / Reconnect")
				}
				a.post(func() {
					if a.mt5.gen == gen {
						a.mt5Err = shorten(msg, 180)
					}
				})
				return
			default:
			}
			if st, err := probe(800 * time.Millisecond); err == nil {
				a.post(func() {
					if a.mt5.gen != gen {
						return
					}
					a.mt5.status = st
					a.mt5.starting = false
					a.loadMT5WithForce(true)
				})
				return
			}
			time.Sleep(400 * time.Millisecond)
		}
		a.stopMT5Bridge()
		a.post(func() {
			if a.mt5.gen == gen {
				a.mt5Err = lang.T("Timed out waiting for MT5 bridge; open MT5 and sign in first")
			}
		})
	})
}
