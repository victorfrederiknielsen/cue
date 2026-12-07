package proc

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"strconv"

	"golang.org/x/sys/unix"
)

func fromKinfo(k *unix.KinfoProc) Info {
	st := k.Proc.P_starttime
	return Info{
		PID:   int(k.Proc.P_pid),
		PPID:  int(k.Eproc.Ppid),
		PGID:  int(k.Eproc.Pgid),
		Start: int64(st.Sec)*1_000_000 + int64(st.Usec),
		Comm:  cstr(k.Proc.P_comm[:]),
	}
}

func cstr(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

// Get returns one process, or an error when it does not exist.
func Get(pid int) (Info, error) {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return Info{}, err
	}
	if k.Proc.P_pid == 0 && pid != 0 {
		return Info{}, errors.New("no such process")
	}
	return fromKinfo(k), nil
}

// All returns every process.
func All() ([]Info, error) {
	ks, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	out := make([]Info, 0, len(ks))
	for i := range ks {
		out = append(out, fromKinfo(&ks[i]))
	}
	return out, nil
}

// Env returns the environment of a process that runs as this user.
func Env(pid int) ([]string, error) {
	buf, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return nil, err
	}
	if len(buf) < 4 {
		return nil, errors.New("short procargs")
	}
	argc := int(binary.LittleEndian.Uint32(buf[:4]))
	rest := buf[4:]
	// Executable path, then padding NULs.
	i := bytes.IndexByte(rest, 0)
	if i < 0 {
		return nil, errors.New("bad procargs")
	}
	rest = rest[i:]
	for len(rest) > 0 && rest[0] == 0 {
		rest = rest[1:]
	}
	parts := bytes.Split(rest, []byte{0})
	var env []string
	for idx, p := range parts {
		if idx < argc {
			continue
		}
		if len(p) == 0 {
			break
		}
		env = append(env, string(p))
	}
	return env, nil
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
	var pid int
	var serr error
	err = raw.Control(func(fd uintptr) {
		pid, serr = unix.GetsockoptInt(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERPID)
	})
	if err != nil {
		return 0, err
	}
	return pid, serr
}

// BootTime returns the kernel boot time in seconds.
func BootTime() int64 {
	tv, err := unix.SysctlTimeval("kern.boottime")
	if err != nil {
		return 0
	}
	return tv.Sec
}

// BootID returns a value that changes on each boot: kern.boottime seconds as a decimal.
func BootID() string {
	b := BootTime()
	if b == 0 {
		return ""
	}
	return strconv.FormatInt(b, 10)
}

// WakeTime returns the last wake time in seconds, or 0.
func WakeTime() int64 {
	tv, err := unix.SysctlTimeval("kern.waketime")
	if err != nil {
		return 0
	}
	return tv.Sec
}
