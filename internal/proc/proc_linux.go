package proc

import (
	"bytes"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// parseStat reads one line of /proc/<pid>/stat. The name (comm) is the text between the
// first "(" and the last ")", because a name can hold ")". Start is field 22, starttime,
// in clock ticks since boot.
func parseStat(b []byte) (Info, error) {
	open := bytes.IndexByte(b, '(')
	end := bytes.LastIndexByte(b, ')')
	if open < 0 || end < open {
		return Info{}, errors.New("bad stat line")
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b[:open])))
	if err != nil {
		return Info{}, errors.New("bad stat pid")
	}
	// Fields after the name start at field 3 (state).
	f := strings.Fields(string(b[end+1:]))
	if len(f) < 20 {
		return Info{}, errors.New("short stat line")
	}
	ppid, err1 := strconv.Atoi(f[1])
	pgid, err2 := strconv.Atoi(f[2])
	start, err3 := strconv.ParseInt(f[19], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return Info{}, errors.New("bad stat field")
	}
	return Info{PID: pid, PPID: ppid, PGID: pgid, Start: start, Comm: string(b[open+1 : end])}, nil
}

// Get returns one process, or an error when it does not exist.
func Get(pid int) (Info, error) {
	if pid < 0 {
		return Info{}, errors.New("no such process")
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return Info{}, err
	}
	return parseStat(b)
}

// All returns every process.
func All() ([]Info, error) {
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	out := make([]Info, 0, len(ents))
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		// A process can exit between the read of /proc and the Get.
		if i, err := Get(pid); err == nil {
			out = append(out, i)
		}
	}
	return out, nil
}

// Env returns the environment of a process that runs as this user.
func Env(pid int) ([]string, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return nil, err
	}
	parts := strings.Split(string(b), "\x00")
	if n := len(parts); n > 0 && parts[n-1] == "" {
		parts = parts[:n-1]
	}
	return parts, nil
}

// Args returns the argument list of a process that runs as this user. The process can
// change these bytes in its own memory, so check Exe too.
func Args(pid int) ([]string, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return nil, errors.New("no arguments")
	}
	parts := strings.Split(string(b), "\x00")
	if n := len(parts); n > 0 && parts[n-1] == "" {
		parts = parts[:n-1]
	}
	return parts, nil
}

// Exe returns the path of the executable file of a process, as the kernel knows it
// (/proc/<pid>/exe). The process cannot change it.
func Exe(pid int) (string, error) {
	return os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
}

// ExeFile returns the file information of the executable file of a process. It follows
// /proc/<pid>/exe to the file itself, so it works for a process in another mount
// namespace, such as the sandbox of a run.
func ExeFile(pid int) (os.FileInfo, error) {
	return os.Stat("/proc/" + strconv.Itoa(pid) + "/exe")
}

// PeerPID returns the process ID on the other end of a Unix socket connection.
func PeerPID(c net.Conn) (int, error) {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return 0, errors.New("not a unix socket")
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0, err
	}
	var cred *unix.Ucred
	var serr error
	err = raw.Control(func(fd uintptr) {
		cred, serr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	})
	if err != nil {
		return 0, err
	}
	if serr != nil {
		return 0, serr
	}
	return int(cred.Pid), nil
}

// BootTime returns the kernel boot time in seconds, from the btime line of /proc/stat.
func BootTime() int64 {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "btime "); ok {
			n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			if err != nil {
				return 0
			}
			return n
		}
	}
	return 0
}

// BootID returns a value that changes on each boot: the kernel's random boot ID.
func BootID() string {
	b, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// WakeTime returns 0. Linux has no wake time, and under systemd the watchdog does not
// need one.
func WakeTime() int64 {
	return 0
}
