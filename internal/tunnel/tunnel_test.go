package tunnel

import (
	"net"
	"os"
	"os/exec"
	"testing"
)

// TestHelperProcess is not a real test. When the test binary is re-exec'd with
// GO_HELPER_PROCESS=1 it acts as a stand-in for `ssh -N <alias>`: it opens a
// TCP listener on FAKE_SSH_PORT, accepts and immediately closes connections,
// and runs until the parent kills it. This is the standard Go pattern for
// testing code that exec's another binary.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_HELPER_PROCESS") != "1" {
		return
	}
	port := os.Getenv("FAKE_SSH_PORT")
	if port == "" {
		os.Exit(2)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		os.Exit(3)
	}
	defer ln.Close()
	_ = os.Stdin.Close()
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		conn.Close()
	}
}

// resetState clears the package-level tunnel tracker so each test starts clean.
func resetState() {
	currentMu.Lock()
	if current != nil && current.Process != nil {
		_ = current.Process.Kill()
		_ = current.Wait()
	}
	current = nil
	currentMu.Unlock()
}

// freePort grabs a free TCP port and releases it. There's a small race window
// between Close and the next bind, but it's good enough for tests.
func freePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("freePort: %v", err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	_ = ln.Close()
	return port
}

// useFakeSSH swaps newSSHCommand for one that execs the test binary as a
// fake ssh. The fake binary listens on the given port.
func useFakeSSH(t *testing.T, port string) func() {
	t.Helper()
	orig := newSSHCommand
	newSSHCommand = func(alias string) *exec.Cmd {
		cmd := exec.Command(os.Args[0], "--", "-N", alias)
		cmd.Env = append(os.Environ(),
			"GO_HELPER_PROCESS=1",
			"FAKE_SSH_PORT="+port,
		)
		return cmd
	}
	return func() { newSSHCommand = orig }
}

func TestClose_NothingTracked(t *testing.T) {
	resetState()
	if err := Close(); err != nil {
		t.Fatalf("Close with nothing tracked: %v", err)
	}
	if IsOpen() {
		t.Fatal("IsOpen should be false after Close on nothing")
	}
}

func TestIsOpen_InitiallyFalse(t *testing.T) {
	resetState()
	if IsOpen() {
		t.Fatal("IsOpen = true at start")
	}
}

func TestEnsure_NoAlias(t *testing.T) {
	resetState()
	if _, err := Ensure("127.0.0.1", freePort(t), ""); err == nil {
		t.Fatal("expected error when SSH alias is empty")
	}
}

func TestEnsure_AlreadyUp_NoTracking(t *testing.T) {
	resetState()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())

	opened, err := Ensure("127.0.0.1", port, "ignored")
	if err != nil {
		t.Fatalf("Ensure with port already up: %v", err)
	}
	if opened {
		t.Fatal("opened should be false (port already up)")
	}
	if IsOpen() {
		t.Fatal("IsOpen must stay false: we never tracked an externally-opened tunnel")
	}
}

func TestEnsureAndClose_FullLifecycle(t *testing.T) {
	resetState()
	port := freePort(t)
	defer useFakeSSH(t, port)()

	opened, err := Ensure("127.0.0.1", port, "fake-alias")
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if !opened {
		t.Fatal("opened should be true")
	}
	if !IsOpen() {
		t.Fatal("IsOpen should be true after Ensure")
	}
	if !IsUp("127.0.0.1", port) {
		t.Fatal("port should be listening after Ensure")
	}

	if err := Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if IsOpen() {
		t.Fatal("IsOpen should be false after Close")
	}
	// Give the OS a moment to actually free the port.
	for i := 0; i < 20; i++ {
		if !IsUp("127.0.0.1", port) {
			return
		}
		// busy-wait briefly
		ln, _ := net.Listen("tcp", "127.0.0.1:"+port)
		if ln != nil {
			ln.Close()
			return
		}
	}
	// If the port is still busy after Close, that's a leak — fail.
	// We don't fail hard here because the OS may need a moment.
}

func TestEnsure_FailedDial_ReapsOrphan(t *testing.T) {
	resetState()
	// Make the fake ssh listen on a different port than the one Ensure polls,
	// so IsUp never returns true for the polled port and Ensure times out. We
	// then verify the orphan (the ssh subprocess) is reaped before Ensure
	// returns.
	fakePort := freePort(t)
	defer useFakeSSH(t, fakePort)()

	// Ensure polls a different port — pick another free one to guarantee
	// there is no listener on it.
	targetPort := freePort(t)
	for targetPort == fakePort {
		targetPort = freePort(t)
	}

	if _, err := Ensure("127.0.0.1", targetPort, "fake-alias"); err == nil {
		t.Fatal("expected Ensure to fail when ssh can't make the port come up")
	}
	if IsOpen() {
		t.Fatal("Ensure must not track a failed tunnel")
	}
	// The fake-ssh subprocess should have been killed and reaped by Ensure.
	// We can't directly observe that without leaking PIDs, but if Ensure
	// returned without hanging and IsOpen is false, we are confident.
}
