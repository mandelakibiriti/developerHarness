// Package supervisor starts and stops the tools the harness owns. Each tool
// runs in its own process group so a stop signal reaches its children
// (npm -> next, ./start.sh -> python, etc.).
package supervisor

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/proc"
)

// Process is one managed tool process.
type Process struct {
	tool config.Tool
	cmd  *exec.Cmd

	mu   sync.Mutex
	done chan struct{}
	err  error
}

// Start launches tool.Command in its own process group, logging to
// logDir/<id>.log.
func Start(tool config.Tool, logDir string) (*Process, error) {
	cmd := exec.Command(tool.Command[0], tool.Command[1:]...)
	if tool.Cwd != "" {
		cmd.Dir = tool.Cwd
	}
	cmd.Env = append(os.Environ(), flattenEnv(tool.Env)...)
	proc.Group(cmd)

	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(logDir, tool.ID+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	cmd.Stdout = f
	cmd.Stderr = f

	if err := cmd.Start(); err != nil {
		f.Close()
		return nil, fmt.Errorf("start %s: %w", tool.ID, err)
	}

	p := &Process{tool: tool, cmd: cmd, done: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		p.mu.Lock()
		p.err = err
		p.mu.Unlock()
		f.Close()
		close(p.done)
	}()
	return p, nil
}

func flattenEnv(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	return out
}

// Done is closed when the process exits.
func (p *Process) Done() <-chan struct{} { return p.done }

// Pid is the process id (also the process-group id).
func (p *Process) Pid() int { return p.cmd.Process.Pid }

// Running reports whether the process has not yet exited.
func (p *Process) Running() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

// Err returns the exit error once the process has finished.
func (p *Process) Err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

// RunStop runs the tool's explicit stop command, if it has one, in the tool's
// folder and environment.
func (p *Process) RunStop(timeout time.Duration) error {
	if len(p.tool.Stop) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.tool.Stop[0], p.tool.Stop[1:]...)
	cmd.Dir = p.tool.Cwd
	cmd.Env = append(os.Environ(), flattenEnv(p.tool.Env)...)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("stop command for %s: %w", p.tool.ID, err)
	}
	return nil
}

// Stop sends SIGTERM to the whole process group, waits up to grace, then SIGKILLs.
func (p *Process) Stop(grace time.Duration) error {
	pgid := p.cmd.Process.Pid
	if err := proc.Terminate(pgid); err != nil {
		_ = p.cmd.Process.Signal(os.Interrupt)
	}
	select {
	case <-p.done:
		return nil
	case <-time.After(grace):
	}
	_ = proc.Kill(pgid)
	_ = p.cmd.Process.Kill()
	<-p.done
	return fmt.Errorf("%s did not exit within %s; killed", p.tool.ID, grace)
}
