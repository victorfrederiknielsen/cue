package proc

import (
	"net"
	"os"
	"os/exec"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// skipInSandbox skips a test that the sandbox of a run makes fail: it refuses the
// kern.boottime sysctl.
func skipInSandbox(t *testing.T) {
	t.Helper()
	if os.Getenv("CUE_TEST_SANDBOX") != "" {
		t.Skip("CUE_TEST_SANDBOX is set: the sandbox of a run refuses the kern.boottime sysctl")
	}
}

func TestSelf(t *testing.T) {
	skipInSandbox(t)
	me, err := Get(os.Getpid())
	if err != nil || me.Start == 0 || me.PPID != os.Getppid() {
		t.Fatalf("got %+v %v", me, err)
	}
	if !Alive(os.Getpid(), me.Start) || Alive(os.Getpid(), me.Start+1) {
		t.Fatal("alive check is wrong")
	}
	// macOS hides the environment of platform binaries, so use a non-system one.
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	cmd := exec.Command(py, "-c", "import time; time.sleep(5)")
	cmd.Env = append(os.Environ(), "CUE_RUN_ID=rtest1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	var v string
	for i := 0; i < 20 && v == ""; i++ {
		time.Sleep(50 * time.Millisecond)
		v = EnvValue(cmd.Process.Pid, "CUE_RUN_ID")
	}
	if v != "rtest1" {
		t.Logf("env of %s not readable (%q); a platform binary hides it", py, v)
	}
	found := false
	for _, d := range Descendants(os.Getpid(), 0) {
		if d.PID == cmd.Process.Pid {
			found = true
		}
	}
	if !found {
		t.Fatal("child not in descendants")
	}
	if BootTime() == 0 {
		t.Fatal("no boot time")
	}
}

func TestStableIdentity(t *testing.T) {
	skipInSandbox(t)
	a, err1 := Get(os.Getpid())
	b, err2 := Get(os.Getpid())
	if err1 != nil || err2 != nil || a.Start != b.Start {
		t.Fatalf("start changed: %d %d (%v %v)", a.Start, b.Start, err1, err2)
	}
	id := BootID()
	if id == "" || BootID() != id {
		t.Fatalf("boot ID is empty or changed: %q", id)
	}
}

func TestPeerPID(t *testing.T) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	conn := func(fd int) net.Conn {
		f := os.NewFile(uintptr(fd), "socketpair")
		defer f.Close()
		c, err := net.FileConn(f)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	a, b := conn(fds[0]), conn(fds[1])
	defer a.Close()
	defer b.Close()
	pid, err := PeerPID(a)
	if err != nil || pid != os.Getpid() {
		t.Fatalf("PeerPID = %d, %v; want %d", pid, err, os.Getpid())
	}
}

func TestExeAndArgs(t *testing.T) {
	cmd := exec.Command("/bin/sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	exe, err := Exe(cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	a, err1 := os.Stat(exe)
	b, err2 := os.Stat("/bin/sleep")
	if err1 != nil || err2 != nil || !os.SameFile(a, b) {
		t.Fatalf("Exe = %q (%v, %v); want /bin/sleep", exe, err1, err2)
	}
	var args []string
	for i := 0; i < 50; i++ {
		// The kernel shows the new arguments only after the exec.
		if args, err = Args(cmd.Process.Pid); err == nil && len(args) == 2 && args[1] == "30" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil || len(args) != 2 || args[0] != "/bin/sleep" || args[1] != "30" {
		t.Fatalf("Args = %q, %v", args, err)
	}
	if _, err := Exe(1 << 30); err == nil {
		t.Fatal("Exe of a missing process has no error")
	}
}
