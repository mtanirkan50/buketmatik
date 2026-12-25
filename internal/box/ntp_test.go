package box

import (
	"context"
	"encoding/binary"
	"net"
	"testing"
	"time"
)

func timeServer(t *testing.T, answer func(q []byte) []byte) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	go func() {
		q := make([]byte, 128)
		for {
			n, from, err := conn.ReadFrom(q)
			if err != nil {
				return
			}
			conn.WriteTo(answer(q[:n]), from)
		}
	}()
	return conn.LocalAddr().String()
}

func TestNetworkTime(t *testing.T) {
	want := time.Date(2026, 12, 25, 10, 30, 0, 500_000_000, time.UTC)
	reply := func(q []byte) []byte {
		p := make([]byte, 48)
		p[0], p[1] = 4<<3|4, 2
		copy(p[24:], q[40:48])
		binary.BigEndian.PutUint32(p[40:], uint32(want.Unix()+2208988800))
		binary.BigEndian.PutUint32(p[44:], 1<<31)
		return p
	}
	good := timeServer(t, reply)
	unsynced := timeServer(t, func(q []byte) []byte { p := reply(q); p[1] = 0; return p })
	stray := timeServer(t, func(q []byte) []byte { p := reply(q); p[24]++; return p })

	got, err := NetworkTime(context.Background(), unsynced, stray, good)
	if err != nil {
		t.Fatal(err)
	}
	if d := got.Sub(want); d < 0 || d > 2*time.Second {
		t.Fatalf("got %s, want %s", got, want)
	}
	if _, err := NetworkTime(context.Background(), unsynced); err == nil {
		t.Fatal("a server that does not know the time was believed")
	}
	if _, err := NetworkTime(context.Background()); err == nil {
		t.Fatal("no server, but a time")
	}
}
