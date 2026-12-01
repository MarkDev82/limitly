// Package proc runs external CLIs the way a background monitor should:
// no console window, stdin closed, hard timeout, and the whole process tree
// killed when the deadline hits (or when cleanusage itself dies).
package proc

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// ErrTimeout is returned when a command exceeded its deadline.
var ErrTimeout = errors.New("timed out")

// Cmd describes a process to run.
type Cmd struct {
	Name string
	Args []string
	Dir  string
	Env  []string // extra KEY=VALUE entries appended to the inherited env
}

// Result is the outcome of Run.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
	Elapsed  time.Duration
}

func build(c Cmd) *exec.Cmd {
	cmd := exec.Command(c.Name, c.Args...)
	cmd.Dir = c.Dir
	cmd.WaitDelay = 3 * time.Second // never hang on a grandchild holding a pipe
	if len(c.Env) > 0 {
		cmd.Env = append(os.Environ(), c.Env...)
	}
	prepare(cmd)
	return cmd
}

// Run executes the command with stdin attached to the null device, collects
// stdout/stderr and enforces timeout/ctx. A non-zero exit code is NOT an
// error: inspect Result.ExitCode.
func Run(ctx context.Context, timeout time.Duration, c Cmd) (Result, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := build(c)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.Stdin = nil // os.DevNull

	if err := cmd.Start(); err != nil {
		return Result{}, err
	}
	kill := attach(cmd)

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	var err error
	select {
	case err = <-done:
	case <-ctx.Done():
		kill()
		<-done
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = ErrTimeout
		} else {
			err = ctx.Err()
		}
	}
	kill() // reap any stragglers left in the tree

	res := Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), Elapsed: time.Since(start)}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			res.ExitCode = ee.ExitCode()
			return res, nil
		}
		return res, err
	}
	return res, nil
}

// Proc is a long-lived child with piped stdin/stdout, used for JSON-RPC.
type Proc struct {
	cmd    *exec.Cmd
	Stdin  io.WriteCloser
	Stdout io.ReadCloser
	kill   func()
	once   sync.Once
	stderr *bytes.Buffer
}

// Start launches the command with piped stdin/stdout. Stderr is captured.
// The caller must call Close.
func Start(c Cmd) (*Proc, error) {
	cmd := build(c)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	p := &Proc{cmd: cmd, Stdin: stdin, Stdout: stdout, stderr: &bytes.Buffer{}}
	cmd.Stderr = p.stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p.kill = attach(cmd)
	return p, nil
}

// Stderr returns what the child has written to stderr so far.
func (p *Proc) Stderr() string { return p.stderr.String() }

// Close kills the whole process tree and reaps the child.
func (p *Proc) Close() {
	p.once.Do(func() {
		_ = p.Stdin.Close()
		p.kill()
		_ = p.cmd.Wait()
	})
}
