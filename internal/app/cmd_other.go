//go:build !windows
// +build !windows

package app

import "os/exec"

func configureCmdForOS(_ *exec.Cmd) {}
