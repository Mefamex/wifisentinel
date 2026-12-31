//go:build windows

package lockfile

import (
	"errors"
	"os"
	"strconv"
	"syscall"
)

// ErrLocked is returned when another process already holds the lock.
var ErrLocked = errors.New("another wifisentinel instance is already running")

// errorSharingViolation is Win32 ERROR_SHARING_VIOLATION (32); Go's
// syscall package does not export it.
const errorSharingViolation syscall.Errno = 32

func isSharingViolation(err error) bool { return errors.Is(err, errorSharingViolation) }

// Lock is an acquired exclusive file handle.
type Lock struct {
	handle syscall.Handle
	path   string
}

// Acquire opens path with no sharing so a second instance fails immediately.
func Acquire(path string) (*Lock, error) {
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	handle, err := syscall.CreateFile(
		ptr,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0,   // no sharing
		nil, // default security
		syscall.OPEN_ALWAYS,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		if errors.Is(err, errorSharingViolation) || errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
			return nil, ErrLocked
		}
		return nil, err
	}
	_, _ = syscall.SetFilePointer(handle, 0, nil, syscall.FILE_BEGIN)
	_, _ = syscall.Write(handle, []byte(strconv.Itoa(os.Getpid())+"\n"))
	return &Lock{handle: handle, path: path}, nil
}

// Close releases the handle.
func (l *Lock) Close() error {
	if l == nil || l.handle == 0 {
		return nil
	}
	err := syscall.CloseHandle(l.handle)
	l.handle = 0
	return err
}

// IsLocked reports whether another process holds an exclusive handle.
func IsLocked(path string) bool {
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	handle, err := syscall.CreateFile(
		ptr,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return errors.Is(err, errorSharingViolation) || errors.Is(err, syscall.ERROR_ACCESS_DENIED)
	}
	_ = syscall.CloseHandle(handle)
	return false
}
