package player

import "net"

// NewWithStart lets tests replace the mpv process with a fake connection.
func NewWithStart(start func() (net.Conn, error)) *Player { return newPlayer(start) }
