package proc

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The test binary doubles as the child process (classic helper-process trick).
func TestMain(m *testing.M) {
	switch os.Getenv("PROC_TEST_HELPER") {
	case "sleep":
		time.Sleep(time.Minute)
		os.Exit(0)
	case "echo":
		fmt.Print("hello")
		fmt.Fprint(os.Stderr, "oops")
		os.Exit(3)
	case "tree":
		c := exec.Command(os.Args[0])
		c.Env = append(os.Environ(), "PROC_TEST_HELPER=sleep")
		if err := c.Start(); err != nil {
			os.Exit(9)
		}
		fmt.Println(c.Process.Pid)
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func helper(mode string) Cmd {
	return Cmd{Name: os.Args[0], Env: []string{"PROC_TEST_HELPER=" + mode}}
}

func TestRunCapturesOutputAndExitCode(t *testing.T) {
	res, err := Run(context.Background(), 20*time.Second, helper("echo"))
	if err != nil {
		t.Fatal(err)
	}
	if string(res.Stdout) != "hello" || string(res.Stderr) != "oops" || res.ExitCode != 3 {
		t.Fatalf("got stdout=%q stderr=%q code=%d", res.Stdout, res.Stderr, res.ExitCode)
	}
}

func TestRunMissingBinary(t *testing.T) {
	if _, err := Run(context.Background(), time.Second, Cmd{Name: "definitely-not-a-real-binary-xyz"}); err == nil {
		t.Fatal("expected an error")
	}
}

func TestRunTimeoutKillsTheWholeTree(t *testing.T) {
	start := time.Now()
	res, err := Run(context.Background(), 2*time.Second, helper("tree"))
	if err != ErrTimeout {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
	if el := time.Since(start); el > 10*time.Second {
		t.Fatalf("took %v to give up", el)
	}
	pid, perr := strconv.Atoi(strings.TrimSpace(string(res.Stdout)))
	if perr != nil {
		t.Fatalf("grandchild pid not captured (%q): %v", res.Stdout, perr)
	}
	deadline := time.Now().Add(5 * time.Second)
	for alive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("grandchild %d survived the timeout", pid)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestRunHonoursContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(500 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := Run(ctx, time.Minute, helper("sleep"))
	if err == nil || time.Since(start) > 10*time.Second {
		t.Fatalf("cancel not honoured: err=%v after %v", err, time.Since(start))
	}
}

func TestStartClose(t *testing.T) {
	p, err := Start(helper("sleep"))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { p.Close(); p.Close(); close(done) }() // idempotent
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Close hung")
	}
}
