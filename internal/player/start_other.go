//go:build !unix && !windows

package player

import "net"

// No player on systems other than Unix and Windows.
func startMPV(string) (net.Conn, error) { return nil, ErrUnsupported }
