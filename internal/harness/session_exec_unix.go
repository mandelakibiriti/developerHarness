//go:build !windows

package harness

import "syscall"

func execAgent(argv, env []string) error { return syscall.Exec(argv[0], argv, env) }
