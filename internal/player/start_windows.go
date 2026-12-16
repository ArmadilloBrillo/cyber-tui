package player

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// startMPV runs mpv with its IPC on the client end of a named pipe that only
// this user can open and that is connected before mpv starts. mpv inherits
// that handle alone (os/exec passes an explicit handle list), and quits when
// our end closes, also when the TUI is killed.
//
// Not run on Windows yet: written from the mpv manual and the Win32 docs.
func startMPV(bin string) (net.Conn, error) {
	// Default PATHEXT finds mpv.com first: a console wrapper that starts
	// mpv.exe. Start mpv.exe itself so the handle reaches the real player.
	if strings.EqualFold(filepath.Ext(bin), ".com") {
		if exe := strings.TrimSuffix(bin, filepath.Ext(bin)) + ".exe"; fileExists(exe) {
			bin = exe
		}
	}

	var id [8]byte
	rand.Read(id[:])
	name, err := windows.UTF16PtrFromString(`\\.\pipe\cyber-tui-mpv-` + hex.EncodeToString(id[:]))
	if err != nil {
		return nil, err
	}
	sa, err := ownerOnly()
	if err != nil {
		return nil, err
	}

	// mpv requires a duplex pipe with overlapped I/O; one instance, and no
	// remote clients, so nothing else can take the pipe.
	ours, err := windows.CreateNamedPipe(name,
		windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS,
		1, 64<<10, 64<<10, 0, sa)
	if err != nil {
		return nil, fmt.Errorf("create pipe: %w", err)
	}
	sa.InheritHandle = 1
	theirs, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, sa,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		windows.CloseHandle(ours)
		return nil, fmt.Errorf("open pipe: %w", err)
	}
	// The client is connected now; ConnectNamedPipe would only report
	// ERROR_PIPE_CONNECTED.
	defer windows.CloseHandle(theirs)

	cmd := exec.Command(bin, append(mpvArgs, fmt.Sprintf("--input-ipc-client=handle://%d", theirs))...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		AdditionalInheritedHandles: []syscall.Handle{syscall.Handle(theirs)},
		CreationFlags:              windows.CREATE_NO_WINDOW,
	}
	if err := cmd.Start(); err != nil {
		windows.CloseHandle(ours)
		return nil, err
	}
	go cmd.Wait()
	// An overlapped handle goes on Go's poller, so Close interrupts a
	// blocked Read and SetWriteDeadline works.
	return pipeConn{os.NewFile(uintptr(ours), "mpv-ipc")}, nil
}

// ownerOnly gives the pipe a DACL that grants access to the current user
// only; the default one lets every local user read from it.
func ownerOnly() (*windows.SecurityAttributes, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + u.User.Sid.String() + ")")
	if err != nil {
		return nil, err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	return sa, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// pipeConn lets the pipe stand in for the net.Conn the player reads and
// writes; net.FileConn does not support Windows.
type pipeConn struct{ *os.File }

func (pipeConn) LocalAddr() net.Addr  { return nil }
func (pipeConn) RemoteAddr() net.Addr { return nil }
