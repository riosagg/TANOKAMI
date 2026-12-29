//go:build windows && (amd64 || arm64)

package api

import (
	"net"
	"os"
	"testing"
)

func TestClientSocketOwner(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	outgoing, err := net.Dial("tcp4", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer outgoing.Close()
	incoming, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer incoming.Close()
	client := incoming.RemoteAddr().(*net.TCPAddr).AddrPort()
	server := incoming.LocalAddr().(*net.TCPAddr).AddrPort()
	pid, opened := clientSocket(client, server)
	if int(pid) != os.Getpid() || opened == 0 {
		t.Fatal("TCP owner or creation time unavailable")
	}
}
