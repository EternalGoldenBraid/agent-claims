package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	sysCreate   = 444
	sysAddRule  = 445
	sysRestrict = 446

	accessExec     = 1 << 0
	accessReadFile = 1 << 2
	accessReadDir  = 1 << 3
	accessRefer    = 1 << 13
	accessTruncate = 1 << 14
	oPath          = 0x200000      // O_PATH
	accessABI1     = (1 << 13) - 1 // bits 0..12
	accessRead     = accessExec | accessReadFile | accessReadDir
)

func llErr(what string, e syscall.Errno) error {
	return fmt.Errorf("landlock %s: %w", what, e)
}

// fenceAndExec allows reading everywhere and writing only under rw, then
// replaces this process with cmd. The fence cannot be lifted and children
// inherit it. Landlock restricts the calling thread, and execve carries that
// thread's restriction into the new program, so the thread is locked.
func fenceAndExec(rw []string, cmd []string) error {
	runtime.LockOSThread()

	abi, _, e := syscall.Syscall(sysCreate, 0, 0, 1)
	if e != 0 || int(abi) < 1 {
		return fmt.Errorf("Landlock is not available on this kernel")
	}
	handled := uint64(accessABI1)
	if abi >= 2 {
		handled |= accessRefer
	}
	if abi >= 3 {
		handled |= accessTruncate
	}
	fd, _, e := syscall.Syscall(sysCreate, uintptr(unsafe.Pointer(&handled)), 8, 0)
	if e != 0 {
		return llErr("create ruleset", e)
	}

	allow := func(path string, access uint64) error {
		pfd, err := syscall.Open(path, oPath|syscall.O_CLOEXEC, 0)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		defer syscall.Close(pfd)
		var attr [12]byte
		binary.LittleEndian.PutUint64(attr[0:8], access&handled)
		binary.LittleEndian.PutUint32(attr[8:12], uint32(pfd))
		if _, _, e := syscall.Syscall6(sysAddRule, fd, 1, uintptr(unsafe.Pointer(&attr[0])), 0, 0, 0); e != 0 {
			return llErr("add rule "+path, e)
		}
		return nil
	}

	if err := allow("/", accessRead); err != nil {
		return err
	}
	for _, p := range rw {
		if err := allow(p, handled); err != nil {
			return err
		}
	}
	if _, _, e := syscall.Syscall6(syscall.SYS_PRCTL, 38, 1, 0, 0, 0, 0); e != 0 { // NO_NEW_PRIVS
		return llErr("no_new_privs", e)
	}
	if _, _, e := syscall.Syscall(sysRestrict, fd, 0, 0); e != 0 {
		return llErr("restrict self", e)
	}
	syscall.Close(int(fd))

	bin, err := exec.LookPath(cmd[0])
	if err != nil {
		return err
	}
	return syscall.Exec(bin, cmd, os.Environ())
}
