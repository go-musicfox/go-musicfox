//go:build windows

package player

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestWindowsDaemonProcessGuardChildHelper(t *testing.T) {
	if os.Getenv("GO_MUSICFOX_TEST_JOB_CHILD") != "1" {
		return
	}
	fmt.Println("READY")
	time.Sleep(30 * time.Second)
}

func TestWindowsDaemonProcessGuardKillsChildOnClose(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	cmd := exec.Command(exe, "-test.run=^TestWindowsDaemonProcessGuardChildHelper$")
	cmd.Env = append(os.Environ(), "GO_MUSICFOX_TEST_JOB_CHILD=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("Start helper: %v", err)
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}()

	readyCh := make(chan error, 1)
	go func() {
		line, readErr := bufio.NewReader(stdout).ReadString('\n')
		if readErr != nil {
			readyCh <- readErr
			return
		}
		if !strings.Contains(line, "READY") {
			readyCh <- fmt.Errorf("unexpected ready line: %q", line)
			return
		}
		readyCh <- nil
	}()

	select {
	case err := <-readyCh:
		if err != nil {
			t.Fatalf("child failed readiness: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for child process readiness")
	}

	var guard daemonProcessGuard
	if err := guard.assignProcess(cmd.Process.Pid); err != nil {
		t.Fatalf("assignProcess(%d): %v", cmd.Process.Pid, err)
	}

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	guard.close()

	select {
	case <-waitCh:
	case <-time.After(3 * time.Second):
		t.Fatal("child process was not terminated when Job Object handle closed")
	}
}

func TestWindowsCleanupStalePipeSendsQuit(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close()

	lineCh := make(chan string, 1)
	errCh := make(chan error, 1)
	go func() {
		_ = server.SetReadDeadline(time.Now().Add(2 * time.Second))
		line, err := bufio.NewReader(server).ReadString('\n')
		if err != nil {
			errCh <- err
			return
		}
		lineCh <- line
	}()

	calls := 0
	cleanupStalePipe(func() (net.Conn, error) {
		calls++
		if calls == 1 {
			return client, nil
		}
		return nil, errors.New("pipe closed")
	}, time.Second)

	select {
	case err := <-errCh:
		t.Fatalf("failed reading quit command: %v", err)
	case line := <-lineCh:
		if !strings.Contains(line, `"quit"`) {
			t.Fatalf("got %q, want quit command", line)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for stale pipe quit command")
	}

	if calls != 2 {
		t.Fatalf("dial calls = %d, want 2", calls)
	}
}
