//go:build !windows && !guionly

package main

// syspicker_unix.go — the macOS and Linux system dialog, through a program that
// is already on the machine. Every program is started through helperCommandContext
// (the minimal environment, see hardening.go and TestProcessStartsOnlyThroughHardeningHelpers),
// with fixed arguments:
//
//   - macOS: /usr/bin/osascript with a fixed script. The start folder is passed as
//     an argument to the script's run handler, never put into the script text.
//   - Linux: zenity (--file-selection), else kdialog (--getexistingdirectory).
//     The start folder is one argument after a fixed option, and only an absolute
//     path (starting with "/") is passed, so it cannot be read as an option.
//
// The helper gets the desktop variables it cannot run without (DISPLAY and the
// like) and nothing else beyond the usual helper environment.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

const osascriptPath = "/usr/bin/osascript"

// pickerDesktopEnv are the only extra variables a dialog program receives: the
// ones that say which display and session bus to use.
var pickerDesktopEnv = []string{
	"DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY", "XDG_RUNTIME_DIR",
	"DBUS_SESSION_BUS_ADDRESS", "XDG_CURRENT_DESKTOP", "XDG_SESSION_TYPE",
	"DESKTOP_SESSION", "KDE_FULL_SESSION",
}

// platformPickerFacts reports the desktop session, WSL, an SSH login, and which
// dialog program is installed.
func platformPickerFacts() (session, wsl, remote bool, tool string) {
	remote = os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_CLIENT") != "" || os.Getenv("SSH_TTY") != ""
	switch runtime.GOOS {
	case "darwin":
		// There is no cheap, reliable test for a window session on macOS; an SSH
		// login (refused above) is the usual case without one.
		if osExists(osascriptPath) {
			tool = osascriptPath
		}
		return true, false, remote, tool
	case "linux":
		wsl = os.Getenv("WSL_DISTRO_NAME") != "" || os.Getenv("WSL_INTEROP") != "" ||
			strings.Contains(strings.ToLower(osReadSmall("/proc/sys/kernel/osrelease")), "microsoft")
		session = os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
		for _, name := range []string{"zenity", "kdialog"} {
			if p, err := exec.LookPath(name); err == nil {
				tool = p
				break
			}
		}
	}
	return session, wsl, remote, tool
}

func pickerCommand(ctx context.Context, tool string, args ...string) *exec.Cmd {
	cmd := helperCommandContext(ctx, tool, args...)
	for _, k := range pickerDesktopEnv {
		if v := os.Getenv(k); v != "" {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	return cmd
}

// systemDialog runs the dialog program and returns the chosen path.
func systemDialog(ctx context.Context, tool string, file bool, start string) (string, error) {
	var args []string
	switch {
	case tool == osascriptPath:
		args = osascriptArgs(file, start)
	case strings.HasSuffix(tool, "kdialog"):
		args = kdialogArgs(file, start)
	case strings.HasSuffix(tool, "zenity"):
		args = zenityArgs(file, start)
	default:
		return "", errors.New("no dialog program")
	}
	cmd := pickerCommand(ctx, tool, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", errPickerCancelled
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 1 {
			// zenity and kdialog end with 1 when nothing was chosen; osascript with 1
			// and error -128 when the user cancelled.
			if tool != osascriptPath || strings.Contains(errb.String(), "-128") {
				return "", errPickerCancelled
			}
		}
		return "", fmt.Errorf("%s: %s", tool, cleanToolText(errb.String(), 200))
	}
	p := strings.TrimRight(out.String(), "\r\n")
	if len(p) > 1 && strings.HasSuffix(p, "/") {
		p = strings.TrimRight(p, "/")
		if p == "" {
			p = "/"
		}
	}
	return p, nil
}
