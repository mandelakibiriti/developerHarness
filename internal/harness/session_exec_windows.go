//go:build windows

package harness

import "errors"

func execAgent(argv, env []string) error {
	return errors.New("agent sessions need tmux, which runs on macOS and Linux")
}
