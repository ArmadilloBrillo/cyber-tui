//go:build !unix

package player

import "net"

// Windows needs an inherited pipe handle and a Job Object; not done yet.
func startMPV(string) (net.Conn, error) { return nil, ErrUnsupported }
