//go:build unix

package player

import (
	"net"
	"os"
	"os/exec"
	"syscall"
)

// startMPV runs mpv with its IPC on one end of a socketpair. There is no
// socket file another local user could connect to, and mpv quits when our end
// closes, also when the TUI is killed.
func startMPV(bin string) (net.Conn, error) {
	// Our end must not leak into other children (xdg-open, the browser it
	// starts): a leaked copy keeps mpv alive after the TUI dies. macOS has no
	// SOCK_CLOEXEC, so set close-on-exec under ForkLock instead.
	syscall.ForkLock.RLock()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err == nil {
		syscall.CloseOnExec(fds[0])
		syscall.CloseOnExec(fds[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, err
	}
	ours := os.NewFile(uintptr(fds[0]), "mpv-ipc")
	theirs := os.NewFile(uintptr(fds[1]), "mpv-ipc-child")
	defer ours.Close()
	defer theirs.Close()

	cmd := exec.Command(bin, append(mpvArgs, "--input-ipc-client=fd://3")...)
	cmd.ExtraFiles = []*os.File{theirs}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go cmd.Wait()
	return net.FileConn(ours)
}
