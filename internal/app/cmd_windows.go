//go:build windows
// +build windows

package app

import (
	"os/exec"
	"syscall"
)

func configureCmdForOS(cmd *exec.Cmd) {
	// Prevent a console window from popping up when running `php artisan ...`
	// from a GUI application.
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}
