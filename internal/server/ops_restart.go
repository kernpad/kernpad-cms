package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/update"
)

// scheduleSelfRestart arranges for this process to exit and a fresh process to
// start with the same arguments, so startup restore markers are applied.
// Under systemd the process exits non-zero so Restart=on-failure relaunches it.
func (s *Server) scheduleSelfRestart(health string) (string, error) {
	target, err := update.ExePath()
	if err != nil {
		return "", err
	}
	args := append([]string{}, os.Args[1:]...)
	cmdline := strings.Join(quoteArgs(appArgs(target, args)), " ")
	dir := filepath.Join(s.Cfg.DataDir, "updates")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		bat := filepath.Join(dir, "restart-"+time.Now().Format("20060102-150405")+".bat")
		pid := strconv.Itoa(os.Getpid())
		var b strings.Builder
		b.WriteString("@echo off\r\n")
		b.WriteString(":wait\r\n")
		b.WriteString("tasklist /FI \"PID eq " + pid + "\" 2>nul | find \"" + pid + "\" >nul\r\n")
		b.WriteString("if not errorlevel 1 (\r\n")
		b.WriteString("  ping -n 2 127.0.0.1 >nul\r\n")
		b.WriteString("  goto wait\r\n")
		b.WriteString(")\r\n")
		b.WriteString("ping -n 2 127.0.0.1 >nul\r\n")
		b.WriteString("start \"\" " + cmdline + "\r\n")
		b.WriteString("del \"%~f0\"\r\n")
		if err := os.WriteFile(bat, []byte(b.String()), 0o755); err != nil {
			return "", err
		}
		if err := exec.Command("cmd", "/c", "start", "", "/min", bat).Start(); err != nil {
			return "", err
		}
		return "helper", nil
	}
	if os.Getenv("INVOCATION_ID") != "" {
		return "systemd", nil
	}
	if inContainer() {
		// Docker/K8s restarts the container according to its restart policy
		// when PID 1 exits; the in-process restore marker is applied at startup.
		return "container", nil
	}
	script := filepath.Join(dir, "restart-"+time.Now().Format("20060102-150405")+".sh")
	pid := strconv.Itoa(os.Getpid())
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("while kill -0 " + pid + " 2>/dev/null; do sleep 0.2; done\n")
	b.WriteString("sleep 0.5\n")
	b.WriteString("nohup " + cmdline + " >/dev/null 2>&1 &\n")
	b.WriteString("rm -f \"$0\"\n")
	if err := os.WriteFile(script, []byte(b.String()), 0o755); err != nil {
		return "", err
	}
	cmd := exec.Command("/bin/sh", script)
	cmd.SysProcAttr = detachedAttr()
	if err := cmd.Start(); err != nil {
		return "", err
	}
	return "helper", nil
}
