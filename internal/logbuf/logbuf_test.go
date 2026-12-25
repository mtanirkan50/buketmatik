package logbuf

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKeepsTheNewestLines(t *testing.T) {
	b, err := Open("", nil)
	if err != nil {
		t.Fatal(err)
	}
	l := log.New(b, "", 0)
	for i := 1; i <= keepLines+50; i++ {
		l.Printf("line %d", i)
	}
	all, next := b.After(0, 0)
	if len(all) != keepLines || next != keepLines+50 {
		t.Fatalf("%d lines, next %d", len(all), next)
	}
	if all[0].Text != "line 51" || all[len(all)-1].Text != fmt.Sprintf("line %d", keepLines+50) {
		t.Fatalf("first %q, last %q", all[0].Text, all[len(all)-1].Text)
	}
	l.Print("one more")
	fresh, next2 := b.After(next, 200)
	if len(fresh) != 1 || fresh[0].Text != "one more" || next2 != next+1 {
		t.Fatalf("after %d: %v, next %d", next, fresh, next2)
	}
	if few, _ := b.After(0, 3); len(few) != 3 || few[2].Text != "one more" {
		t.Fatalf("limit: %v", few)
	}
	// A page that was open while the service restarted asks with an old, higher number.
	if again, _ := b.After(999999, 5); len(again) != 5 {
		t.Fatalf("after a restart: %d lines", len(again))
	}
}

func TestFileIsRotatedAndHidesLogins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "b.log")
	b, err := Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	l := log.New(b, "", log.LstdFlags)
	l.Print("http://h/get.php?username=SECRETUSER&password=SECRETPASS")
	for i := 0; i < 700; i++ {
		l.Print(strings.Repeat("x", 1000))
	}
	st, err := os.Stat(path)
	if err != nil || st.Size() > maxFile {
		t.Fatalf("log file: %v %v", st, err)
	}
	old, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(old), "SECRET") || !strings.Contains(string(old), "username=***") {
		t.Fatalf("login in the file: %.200s", old)
	}
	if strings.Contains(b.Text(), "SECRET") {
		t.Fatal("login in memory")
	}
}

func TestSeveralLinesAndLongOnes(t *testing.T) {
	b, _ := Open("", nil)
	fmt.Fprintf(b, "a\nb\n")
	fmt.Fprint(b, strings.Repeat("ü", 3000))
	lines, _ := b.After(0, 0)
	if len(lines) != 3 || lines[0].Text != "a" || lines[1].Text != "b" {
		t.Fatalf("%d lines", len(lines))
	}
	if len(lines[2].Text) > maxLine+4 {
		t.Fatalf("long line kept with %d bytes", len(lines[2].Text))
	}
}
