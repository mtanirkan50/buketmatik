// Package logbuf keeps the service's log readable in the web interface: the
// last lines in memory and the same text in a file that stays small. Logins
// are hidden when a line is written, so neither copy ever holds one.
package logbuf

import (
	"io"
	"os"
	"strings"
	"sync"

	"buketmatik/internal/redact"
)

const (
	keepLines = 1000
	maxLine   = 2000
	// maxFile is when the file is moved to <name>.1: the log is in /tmp,
	// which is RAM on a receiver.
	maxFile = 512 << 10
)

// Line is one log line; Seq counts up from 1 for as long as the service runs.
type Line struct {
	Seq  uint64 `json:"seq"`
	Text string `json:"text"`
}

// Buffer is an io.Writer for log.New.
type Buffer struct {
	mu    sync.Mutex
	lines []Line // ring: next is written at lines[seq%keepLines]
	seq   uint64
	path  string
	file  *os.File
	size  int64
	also  io.Writer
}

// Open logs to the file at path (empty: only to memory and also). The file
// is continued, so a restart does not lose what led to it.
func Open(path string, also io.Writer) (*Buffer, error) {
	b := &Buffer{lines: make([]Line, 0, keepLines), path: path, also: also}
	if path == "" {
		return b, nil
	}
	return b, b.open()
}

func (b *Buffer) open() error {
	f, err := os.OpenFile(b.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	b.file, b.size = f, 0
	if st, err := f.Stat(); err == nil {
		b.size = st.Size()
	}
	return nil
}

// Write takes one or more lines, as package log sends them.
func (b *Buffer) Write(p []byte) (int, error) {
	text := redact.Text(strings.TrimRight(string(p), "\r\n"))
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, line := range strings.Split(text, "\n") {
		if len(line) > maxLine {
			line = strings.ToValidUTF8(line[:maxLine], "") + "…"
		}
		b.add(line)
	}
	out := []byte(text + "\n")
	if b.file != nil {
		if b.size+int64(len(out)) > maxFile {
			b.rotate()
		}
		if b.file != nil {
			n, _ := b.file.Write(out) // a full /tmp must not stop the service
			b.size += int64(n)
		}
	}
	if b.also != nil {
		b.also.Write(out)
	}
	return len(p), nil
}

func (b *Buffer) add(text string) {
	b.seq++
	l := Line{Seq: b.seq, Text: text}
	if len(b.lines) < keepLines {
		b.lines = append(b.lines, l)
		return
	}
	b.lines[(b.seq-1)%keepLines] = l
}

func (b *Buffer) rotate() {
	b.file.Close()
	b.file = nil
	os.Rename(b.path, b.path+".1")
	b.open()
}

// After returns the kept lines with a higher Seq, oldest first, at most
// limit of the newest ones, and the Seq to ask with next time.
func (b *Buffer) After(seq uint64, limit int) ([]Line, uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []Line{}
	first := uint64(1)
	if n := uint64(len(b.lines)); b.seq > n {
		first = b.seq - n + 1
	}
	if seq > b.seq {
		seq = 0 // the service restarted: its count began again
	}
	if seq+1 > first {
		first = seq + 1
	}
	if limit > 0 && b.seq+1-first > uint64(limit) {
		first = b.seq + 1 - uint64(limit)
	}
	for s := first; s <= b.seq; s++ {
		out = append(out, b.lines[(s-1)%keepLines])
	}
	return out, b.seq
}

// Text is the whole kept log, for the download and the diagnostics.
func (b *Buffer) Text() string {
	lines, _ := b.After(0, 0)
	var sb strings.Builder
	for _, l := range lines {
		sb.WriteString(l.Text)
		sb.WriteByte('\n')
	}
	return sb.String()
}

// Close closes the file; later lines still reach the memory.
func (b *Buffer) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.file == nil {
		return nil
	}
	err := b.file.Close()
	b.file = nil
	return err
}
