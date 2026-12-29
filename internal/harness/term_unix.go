//go:build !windows

package harness

import (
	"os"
	"os/exec"

	"github.com/creack/pty"
)

type unixPTY struct{ *os.File }

func (p unixPTY) resize(cols, rows int) error {
	return pty.Setsize(p.File, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
}

func init() {
	startPTY = func(cmd *exec.Cmd, cols, rows int) (ptyFile, error) {
		f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
		if err != nil {
			return nil, err
		}
		return unixPTY{f}, nil
	}
}
