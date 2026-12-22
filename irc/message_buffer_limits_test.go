package irc

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Every nick that talks to us gets its own buffer and log file; neither may
// grow without bound.
func TestMessageBuffer_LimitsOpenLogFiles(t *testing.T) {
	mb := NewMessageBuffer(NewEventBus(), 10)
	dir := t.TempDir()
	mb.SetLogDir(dir)
	defer mb.Stop()

	for round := 0; round < 2; round++ { // the second round reopens closed files
		for i := 0; i < 300; i++ {
			mb.append(1, fmt.Sprintf("Bot%d", i), BufferedMessage{Timestamp: time.Now(), Nick: "n", Text: fmt.Sprintf("line %d", round)})
			if len(mb.logFiles) > 64 {
				t.Fatalf("%d log files open after %d nicks", len(mb.logFiles), i+1)
			}
		}
	}
	for i := 0; i < 300; i++ {
		data, err := os.ReadFile(filepath.Join(dir, "1", fmt.Sprintf("Bot%d.log", i)))
		if err != nil {
			t.Fatal(err)
		}
		if n := bytes.Count(data, []byte("\n")); n != 2 || !bytes.Contains(data, []byte("line 0")) || !bytes.Contains(data, []byte("line 1")) {
			t.Fatalf("Bot%d.log = %q, want both lines", i, data)
		}
	}
}

func TestMessageBuffer_LimitsBuffers(t *testing.T) {
	mb := NewMessageBuffer(NewEventBus(), 10)
	at := time.Now()
	add := func(channel string) {
		at = at.Add(time.Millisecond)
		mb.append(1, channel, BufferedMessage{Timestamp: at, Text: "hi"})
	}
	add("#early-but-active")
	add("#early-and-quiet")
	for i := 0; i < 1998; i++ {
		add(fmt.Sprintf("Bot%d", i))
	}
	add("#early-but-active")
	add("Newcomer")

	if len(mb.bufs) > 2000 {
		t.Errorf("%d buffers, want at most 2000", len(mb.bufs))
	}
	if len(mb.GetMessages(1, "#early-and-quiet", time.Time{}, 0)) != 0 {
		t.Error("the buffer with the oldest last message was kept")
	}
	for _, ch := range []string{"#early-but-active", "Bot0", "Newcomer"} {
		if len(mb.GetMessages(1, ch, time.Time{}, 0)) == 0 {
			t.Errorf("%s was dropped", ch)
		}
	}
}

func TestMessageBuffer_LogsAreNotWorldReadable(t *testing.T) {
	mb := NewMessageBuffer(NewEventBus(), 10)
	dir := filepath.Join(t.TempDir(), "logs")
	mb.SetLogDir(dir)
	defer mb.Stop()
	mb.append(1, "#c", BufferedMessage{Timestamp: time.Now(), Text: "hi"})

	for _, p := range []string{dir, filepath.Join(dir, "1"), filepath.Join(dir, "1", "#c.log")} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm&0o027 != 0 {
			t.Errorf("%s has mode %o", p, perm)
		}
	}
}
