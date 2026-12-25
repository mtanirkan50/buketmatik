package box

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"time"
)

// NetworkTime asks time servers (SNTP, RFC 4330) one after another.
func NetworkTime(ctx context.Context, servers ...string) (time.Time, error) {
	err := errors.New("no time server")
	for _, s := range servers {
		if _, _, splitErr := net.SplitHostPort(s); splitErr != nil {
			s = net.JoinHostPort(s, "123")
		}
		var t time.Time
		if t, err = askTime(ctx, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, err
}

func askTime(ctx context.Context, server string) (time.Time, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := new(net.Dialer).DialContext(ctx, "udp", server)
	if err != nil {
		return time.Time{}, err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		conn.SetDeadline(deadline)
	}
	question := make([]byte, 48)
	question[0] = 4<<3 | 3 // version 4, client
	// The answer repeats this, so a stray packet is not taken for one.
	binary.BigEndian.PutUint64(question[40:], uint64(time.Now().UnixNano())|1)
	sent := time.Now()
	if _, err := conn.Write(question); err != nil {
		return time.Time{}, err
	}
	answer := make([]byte, 128)
	n, err := conn.Read(answer)
	if err != nil {
		return time.Time{}, err
	}
	t, err := parseTime(answer[:n], question[40:48])
	return t.Add(time.Since(sent) / 2), err
}

func parseTime(p, asked []byte) (time.Time, error) {
	if len(p) < 48 {
		return time.Time{}, errors.New("time server: short answer")
	}
	if mode := p[0] & 7; mode != 4 {
		return time.Time{}, errors.New("time server: not an answer")
	}
	if p[0]>>6 == 3 || p[1] == 0 || p[1] > 15 {
		return time.Time{}, errors.New("time server: it does not know the time itself")
	}
	if string(p[24:32]) != string(asked) {
		return time.Time{}, errors.New("time server: answer to another question")
	}
	secs, frac := binary.BigEndian.Uint32(p[40:]), binary.BigEndian.Uint32(p[44:])
	if secs == 0 {
		return time.Time{}, errors.New("time server: no time in the answer")
	}
	s := int64(secs)
	if secs < 1<<31 {
		s += 1 << 32 // the count starts again in February 2036
	}
	const since1900 = 2208988800 // seconds from 1900 to 1970
	return time.Unix(s-since1900, int64(frac)*1e9>>32), nil
}
