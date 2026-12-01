//go:build !darwin && !linux

package acp

import "os/exec"

func configureProcess(_ *exec.Cmd) {}
