package queue

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/RealDtx/maxwell-irc/config"
	"github.com/RealDtx/maxwell-irc/db"
	"github.com/RealDtx/maxwell-irc/dcc"
	"github.com/RealDtx/maxwell-irc/irc"
)

// fakeBot is the sending side, written from the DCC RESUME description and not
// with package dcc.
type fakeBot struct {
	r    *raceRig
	data []byte
	port int

	mu      sync.Mutex
	from    int64  // where the next connection starts
	cut     int    // send only this many bytes; 0 = the rest of the file
	stall   bool   // keep the connection open afterwards
	token   string // non-empty: offer passively
	answer  func(nick string, port int, pos int64, token string)
	resumes []int64 // positions asked for
	served  []int   // bytes sent per connection
	log     []string
}

var botResume = regexp.MustCompile(`^DCC RESUME (?:"[^"]*"|\S+) (\d+) (\d+)(?: (\S+))?$`)

func pattern(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7 + i>>8 + i>>16*3)
	}
	return b
}

func newFakeBot(r *raceRig) *fakeBot {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { l.Close() })
	b := &fakeBot{r: r, data: pattern(200 << 10), port: l.Addr().(*net.TCPAddr).Port}
	b.answer = b.accept
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go b.serve(c)
		}
	}()
	r.e.sendCTCP = b.ctcp
	return b
}

func (b *fakeBot) say(nick, ctcp string) {
	b.r.e.bus.Publish(irc.Event{Type: irc.EventIRCMessage, ServerID: b.r.server, Nick: nick,
		Data: map[string]string{"type": "ctcp", "message": ctcp}})
}

// accept agrees to resume and says so.
func (b *fakeBot) accept(nick string, port int, pos int64, token string) {
	b.mu.Lock()
	b.from = pos
	b.mu.Unlock()
	msg := "DCC ACCEPT file.ext " + strconv.Itoa(port) + " " + strconv.FormatInt(pos, 10)
	if token != "" {
		msg += " " + token
	}
	b.say(nick, msg)
}

// ctcp receives what the engine sends to the bot.
func (b *fakeBot) ctcp(_ int64, _, payload string) error {
	b.mu.Lock()
	b.log = append(b.log, payload)
	answer := b.answer
	b.mu.Unlock()
	if m := botResume.FindStringSubmatch(payload); m != nil {
		port, _ := strconv.Atoi(m[1])
		pos, _ := strconv.ParseInt(m[2], 10, 64)
		b.mu.Lock()
		b.resumes = append(b.resumes, pos)
		b.mu.Unlock()
		answer("Bot", port, pos, m[3])
	} else if f := strings.Fields(payload); len(f) == 7 && f[1] == "SEND" { // passive reply: connect
		c, err := net.Dial("tcp", "127.0.0.1:"+f[4])
		if err != nil {
			return err
		}
		go b.serve(c)
	}
	return nil
}

func (b *fakeBot) serve(c net.Conn) {
	defer c.Close()
	b.mu.Lock()
	chunk, stall := b.data[b.from:], b.stall
	if b.cut > 0 && b.cut < len(chunk) {
		chunk = chunk[:b.cut]
	}
	b.from = 0
	b.served = append(b.served, len(chunk))
	b.mu.Unlock()
	c.Write(chunk)
	if !stall {
		c.(*net.TCPConn).CloseWrite()
	}
	io.Copy(io.Discard, c) // the ACKs, until the receiver hangs up
}

func (b *fakeBot) set(fn func()) { b.mu.Lock(); defer b.mu.Unlock(); fn() }

func (b *fakeBot) history() (resumes []int64, served []int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]int64(nil), b.resumes...), append([]int(nil), b.served...)
}

// offer answers the request for download id with a DCC SEND.
func (b *fakeBot) offer(id int64, name string) {
	b.r.e.RegisterPendingRequest(id, b.r.server, "Bot")
	addr := strconv.Itoa(b.port)
	size := " " + strconv.Itoa(len(b.data))
	if b.token != "" {
		addr, size = "0", size+" "+b.token
	}
	b.say("Bot", `DCC SEND "`+name+`" 2130706433 `+addr+size)
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for start := time.Now(); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Since(start) > 4*time.Second {
			t.Fatal("never happened: " + what)
		}
	}
}

func (r *raceRig) waitStatus(id int64, want string) *db.Download {
	r.t.Helper()
	eventually(r.t, "status "+want, func() bool { return r.status(id) == want })
	return r.row(id)
}

func size(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return -1
	}
	return fi.Size()
}

func (r *raceRig) holds() int {
	r.e.transferMu.Lock()
	defer r.e.transferMu.Unlock()
	return len(r.e.activeDestPaths)
}

// interrupted leaves a failed download with have bytes in its .part.
func (b *fakeBot) interrupted(name string, have int) (id int64, temp string) {
	b.r.t.Helper()
	id = b.r.add(1, name).ID
	b.set(func() { b.cut = have })
	b.offer(id, name)
	d := b.r.waitStatus(id, "failed")
	eventually(b.r.t, "name released", func() bool { return b.r.holds() == 0 })
	b.set(func() { b.cut = 0 })
	if d.DestinationPath == "" || size(d.DestinationPath+".part") != int64(have) {
		b.r.t.Fatalf("after the drop: path %q, .part %d bytes, want %d", d.DestinationPath, size(d.DestinationPath+".part"), have)
	}
	return id, d.DestinationPath
}

func (b *fakeBot) retry(id int64, name string) {
	b.r.t.Helper()
	if err := b.r.e.queue.Retry(id); err != nil {
		b.r.t.Fatal(err)
	}
	b.offer(id, name)
}

// done checks that a download arrived complete and identical.
func (b *fakeBot) done(id int64) {
	b.r.t.Helper()
	d := b.r.waitStatus(id, "completed")
	got, err := os.ReadFile(d.DestinationPath)
	if err != nil || !bytes.Equal(got, b.data) {
		b.r.t.Errorf("%s: %d bytes (err %v), want the %d offered", d.DestinationPath, len(got), err, len(b.data))
	}
}

func newResumeRig(t *testing.T) (*raceRig, *fakeBot) {
	t.Helper()
	old := resumeTimeout
	resumeTimeout = 300 * time.Millisecond
	t.Cleanup(func() { resumeTimeout = old })
	r := newRaceRig(t)
	b := newFakeBot(r)
	r.e.Start()
	t.Cleanup(func() {
		select {
		case <-r.e.stopCh:
		default:
			r.e.Stop()
		}
	})
	return r, b
}

const have = 150 << 10
const overlap = 64 << 10

func TestResumeAfterDrop(t *testing.T) {
	r, b := newResumeRig(t)
	id, temp := b.interrupted("a b.mkv", have)
	b.retry(id, "a b.mkv")
	b.done(id)

	resumes, served := b.history()
	if len(resumes) != 1 || resumes[0] != have-overlap {
		t.Errorf("asked to resume at %v, want %d", resumes, have-overlap)
	}
	if rest := len(b.data) - (have - overlap); len(served) != 2 || served[1] != rest {
		t.Errorf("bot sent %v, want only the last %d bytes the second time", served, rest)
	}
	if size(temp+".part") >= 0 {
		t.Error(".part left behind")
	}
	if d := r.row(id); d.DownloadedBytes != int64(len(b.data)) {
		t.Errorf("downloaded %d, want %d", d.DownloadedBytes, len(b.data))
	}
}

func TestNoAcceptStartsOver(t *testing.T) {
	_, b := newResumeRig(t)
	id, _ := b.interrupted("a.mkv", have)
	b.answer = func(string, int, int64, string) {}
	b.retry(id, "a.mkv")
	b.done(id)
	if resumes, served := b.history(); len(resumes) != 1 || served[1] != len(b.data) {
		t.Errorf("asked %v, sent %v", resumes, served)
	}
}

// An ACCEPT that isn't the answer to our RESUME changes nothing: the bot sends
// from 0 here, which only a transfer that ignored it receives intact.
func TestForeignAcceptIgnored(t *testing.T) {
	for name, send := range map[string]func(b *fakeBot, port int, pos int64){
		"other nick": func(b *fakeBot, port int, pos int64) {
			b.say("Other", "DCC ACCEPT a.mkv "+strconv.Itoa(port)+" "+strconv.FormatInt(pos, 10))
		},
		"other port": func(b *fakeBot, port int, pos int64) {
			b.say("Bot", "DCC ACCEPT a.mkv "+strconv.Itoa(port+1)+" "+strconv.FormatInt(pos, 10))
		},
		"other position": func(b *fakeBot, port int, pos int64) {
			b.say("Bot", "DCC ACCEPT a.mkv "+strconv.Itoa(port)+" "+strconv.FormatInt(pos+1, 10))
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, b := newResumeRig(t)
			id, _ := b.interrupted("a.mkv", have)
			b.answer = func(_ string, port int, pos int64, _ string) { send(b, port, pos) }
			b.retry(id, "a.mkv")
			b.done(id)
		})
	}
}

// A wrong ACCEPT must not use up the wait for the right one.
func TestRightAcceptAfterWrongOne(t *testing.T) {
	_, b := newResumeRig(t)
	id, _ := b.interrupted("a.mkv", have)
	b.answer = func(nick string, port int, pos int64, token string) {
		b.say(nick, "DCC ACCEPT a.mkv "+strconv.Itoa(port)+" 1")
		b.accept(nick, port, pos, token)
	}
	b.retry(id, "a.mkv")
	b.done(id)
	if _, served := b.history(); served[1] != len(b.data)-(have-overlap) {
		t.Errorf("sent %v, want a resume", served)
	}
}

func TestResumeOfAnotherFileFails(t *testing.T) {
	r, b := newResumeRig(t)
	id, temp := b.interrupted("a.mkv", have)
	f, _ := os.OpenFile(temp+".part", os.O_WRONLY, 0)
	f.WriteAt([]byte("not this"), have-100)
	f.Close()

	b.retry(id, "a.mkv")
	d := r.waitStatus(id, "failed")
	if !strings.Contains(d.ErrorMessage, "differs") {
		t.Errorf("message %q", d.ErrorMessage)
	}
	if size(temp+".part") >= 0 || size(temp) >= 0 {
		t.Error("partial file of another download kept")
	}
	eventually(t, "name released", func() bool { return r.holds() == 0 })
	b.retry(id, "a.mkv")
	b.done(id)
	if _, served := b.history(); served[len(served)-1] != len(b.data) {
		t.Errorf("sent %v, want the whole file the last time", served)
	}
}

// A bot that resumes without saying so: the data lands at the wrong place and
// must not be resumed from later.
func TestSilentResumeLeavesNothing(t *testing.T) {
	r, b := newResumeRig(t)
	id, temp := b.interrupted("a.mkv", have)
	b.answer = func(_ string, _ int, pos int64, _ string) { b.set(func() { b.from = pos }) }
	b.retry(id, "a.mkv")
	r.waitStatus(id, "failed")
	eventually(t, "name released", func() bool { return r.holds() == 0 })
	if size(temp+".part") >= 0 {
		t.Errorf("shifted .part kept: %d bytes", size(temp+".part"))
	}
}

func TestSmallPartStartsOver(t *testing.T) {
	_, b := newResumeRig(t)
	id, _ := b.interrupted("a.mkv", overlap)
	b.retry(id, "a.mkv")
	b.done(id)
	if resumes, _ := b.history(); len(resumes) != 0 {
		t.Errorf("asked to resume at %v", resumes)
	}
}

func TestStopKeepsPartForTheNextStart(t *testing.T) {
	r, b := newResumeRig(t)
	id := r.add(1, "a.mkv").ID
	b.set(func() { b.cut, b.stall = have, true })
	b.offer(id, "a.mkv")
	var temp string
	eventually(t, "partial data", func() bool {
		temp = r.row(id).DestinationPath
		return temp != "" && size(temp+".part") == have
	})
	r.e.Stop()
	if size(temp+".part") != have {
		t.Fatalf(".part after Stop: %d bytes, want %d", size(temp+".part"), have)
	}

	b.set(func() { b.cut, b.stall = 0, false })
	tempDir, dlDir := r.dirs()
	bus := r.e.bus
	r.e = NewEngine(r.store, bus, r.e.ircMgr, &config.StorageConfig{DownloadsDir: dlDir, TempDir: tempDir, MinFreeSpace: "1MB"}, 2)
	r.e.sendCTCP = b.ctcp
	r.e.Start()
	t.Cleanup(r.e.Stop)
	if s := r.status(id); s != "queued" {
		t.Fatalf("status %s after the restart", s)
	}
	b.offer(id, "a.mkv")
	b.done(id)
	if _, served := b.history(); served[1] != len(b.data)-(have-overlap) {
		t.Errorf("sent %v, want only the rest", served)
	}
}

func TestCancelDeletesPart(t *testing.T) {
	t.Run("running", func(t *testing.T) {
		r, b := newResumeRig(t)
		id := r.add(1, "a.mkv").ID
		b.set(func() { b.cut, b.stall = have, true })
		b.offer(id, "a.mkv")
		var temp string
		eventually(t, "partial data", func() bool {
			temp = r.row(id).DestinationPath
			return temp != "" && size(temp+".part") == have
		})
		if err := r.e.Cancel(id); err != nil {
			t.Fatal(err)
		}
		if size(temp+".part") >= 0 {
			t.Error(".part kept")
		}
		if d := r.row(id); d.DestinationPath != "" {
			t.Errorf("path %q kept", d.DestinationPath)
		}
	})
	for name, retry := range map[string]bool{"failed": false, "queued again": true} {
		t.Run(name, func(t *testing.T) {
			r, b := newResumeRig(t)
			id, temp := b.interrupted("a.mkv", have)
			if retry {
				if err := r.e.queue.Retry(id); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.e.Cancel(id); err != nil {
				t.Fatal(err)
			}
			if size(temp+".part") >= 0 {
				t.Error(".part kept")
			}
		})
	}
}

func TestSameNameNeverSharesPart(t *testing.T) {
	r, b := newResumeRig(t)
	a, temp := b.interrupted("a.mkv", have)
	other := r.add(2, "a.mkv").ID
	b.offer(other, "a.mkv")
	b.done(other)
	if size(temp+".part") != have {
		t.Errorf("first download's .part: %d bytes, want %d", size(temp+".part"), have)
	}
	if r.row(a).DestinationPath != temp {
		t.Errorf("first download lost its path")
	}
}

// A row whose .part is gone must not take over the next download's.
func TestPathHasOneOwner(t *testing.T) {
	r, b := newResumeRig(t)
	a, temp := b.interrupted("a.mkv", have)
	os.Remove(temp + ".part")
	other := r.add(2, "a.mkv").ID
	b.set(func() { b.cut = have })
	b.offer(other, "a.mkv")
	r.waitStatus(other, "failed")
	if got := r.row(other).DestinationPath; got != temp {
		t.Fatalf("setup: second download uses %q, want %q", got, temp)
	}
	if got := r.row(a).DestinationPath; got != "" {
		t.Errorf("first download still claims %q", got)
	}
}

func TestOtherOfferStartsOver(t *testing.T) {
	for name, change := range map[string]func(b *fakeBot) string{
		"other size": func(b *fakeBot) string { b.set(func() { b.data = append(b.data, 'x') }); return "a.mkv" },
		"other name": func(b *fakeBot) string { return "b.mkv" },
	} {
		t.Run(name, func(t *testing.T) {
			r, b := newResumeRig(t)
			r.e.SetMismatchPolicy("keep")
			id, temp := b.interrupted("a.mkv", have)
			b.retry(id, change(b))
			b.done(id)
			if resumes, _ := b.history(); len(resumes) != 0 {
				t.Errorf("asked to resume at %v", resumes)
			}
			if size(temp+".part") >= 0 {
				t.Error("the .part nothing will resume is still there")
			}
		})
	}
}

// A finished file at the old temp path is never written over.
func TestResumeNeverTouchesFinishedFile(t *testing.T) {
	_, b := newResumeRig(t)
	id, temp := b.interrupted("a.mkv", have)
	write(t, temp, "someone else's")
	b.retry(id, "a.mkv")
	b.done(id)
	wantFile(t, temp, "someone else's")
}

func TestPassiveResume(t *testing.T) {
	r, b := newResumeRig(t)
	r.e.SetPassive("41100-41150", "127.0.0.1")
	b.token = "77"
	b.answer = func(string, int, int64, string) {}
	id := r.add(1, "a.mkv").ID
	b.set(func() { b.cut = have })
	b.offer(id, "a.mkv")
	temp := r.waitStatus(id, "failed").DestinationPath
	eventually(t, "name released", func() bool { return r.holds() == 0 })
	if size(temp+".part") != have {
		t.Fatalf("setup: .part %d bytes", size(temp+".part"))
	}
	b.set(func() { b.cut, b.answer, b.log = 0, b.accept, nil })
	b.retry(id, "a.mkv")
	b.done(id)
	b.mu.Lock()
	defer b.mu.Unlock()
	want := "DCC RESUME a.mkv 0 " + strconv.Itoa(have-overlap) + " 77"
	if len(b.log) != 2 || b.log[0] != want || !strings.HasPrefix(b.log[1], "DCC SEND a.mkv ") {
		t.Errorf("sent %q, want RESUME, then our passive reply", b.log)
	}
	if b.served[len(b.served)-1] != len(b.data)-(have-overlap) {
		t.Errorf("sent %v", b.served)
	}
}

// waitingForAccept starts a resume whose ACCEPT never comes.
func waitingForAccept(t *testing.T) (*raceRig, *fakeBot, int64, string) {
	t.Helper()
	r, b := newResumeRig(t)
	id, temp := b.interrupted("a.mkv", have)
	resumeTimeout = time.Minute
	b.answer = func(string, int, int64, string) {}
	b.retry(id, "a.mkv")
	eventually(t, "RESUME", func() bool { got, _ := b.history(); return len(got) == 1 })
	return r, b, id, temp
}

func TestCancelWhileWaitingForAccept(t *testing.T) {
	r, b, id, temp := waitingForAccept(t)
	if err := r.e.Cancel(id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the wait to end", func() bool { return r.holds() == 0 })
	if _, served := b.history(); len(served) != 1 {
		t.Error("connected for a cancelled download")
	}
	if size(temp+".part") >= 0 {
		t.Error(".part kept")
	}
	if s := r.status(id); s != "cancelled" {
		t.Errorf("status %s", s)
	}
}

func TestStopWhileWaitingForAccept(t *testing.T) {
	r, _, id, temp := waitingForAccept(t)
	select {
	case <-r.stop():
	case <-time.After(2 * time.Second):
		t.Fatal("Stop is waiting for the ACCEPT")
	}
	if size(temp+".part") != have {
		t.Errorf(".part %d bytes, want %d", size(temp+".part"), have)
	}
	if s := r.status(id); s != "downloading" {
		t.Errorf("status %s, want downloading so the next start queues it again", s)
	}
}

// The new attempt must not open the .part while the previous one still has it.
func TestResumeWaitsForPreviousTransfer(t *testing.T) {
	r, b := newResumeRig(t)
	id, temp := b.interrupted("a.mkv", have)
	r.e.transferMu.Lock()
	r.e.activeDestPaths[filepath.Base(temp)]++ // the old transfer is still closing
	r.e.transferMu.Unlock()
	b.retry(id, "a.mkv")
	time.Sleep(150 * time.Millisecond)
	if resumes, served := b.history(); len(resumes) != 0 || len(served) != 1 {
		t.Errorf("went ahead while the name was held: asked %v, sent %v", resumes, served)
	}
	r.e.releaseName(filepath.Base(temp))
	b.done(id)
}

// A crash between the last byte and "processing": the file is complete.
func TestRestartWithFinishedDownloadingFile(t *testing.T) {
	r := newRaceRig(t)
	tempDir, dlDir := r.dirs()
	d := r.add(1, "a.mkv")
	temp := write(t, filepath.Join(tempDir, "a.mkv"), "fresh")
	r.e.queue.Update(d.ID, func(cur *db.Download) bool { cur.Status, cur.DestinationPath = "downloading", temp; return true })
	r.restart("ask")
	if s := r.status(d.ID); s != "completed" {
		t.Errorf("status %s, want completed", s)
	}
	wantFile(t, filepath.Join(dlDir, "a.mkv"), "fresh")
}

// Only what is still missing has to fit into temp_dir.
func TestSpaceNeededForResume(t *testing.T) {
	dir := t.TempDir()
	free, err := dcc.GetAvailableSpace(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkSpace(dir, dir, free*2, free*2-10, ""); err != nil {
		t.Errorf("10 missing bytes refused: %v", err)
	}
	if err := checkSpace(dir, dir, free*2, 0, ""); err == nil {
		t.Error("a file twice the free space accepted")
	}
}

// The IRC connection dropped just now: the DCC connection may still work, but
// what is downloaded already must not be thrown away for it.
func TestUnsentResumeKeepsPart(t *testing.T) {
	r, b := newResumeRig(t)
	id, temp := b.interrupted("a.mkv", have)
	r.e.sendCTCP = func(int64, string, string) error { return errors.New("not connected") }
	b.set(func() { b.cut = 1000 })
	b.retry(id, "a.mkv")
	r.waitStatus(id, "failed")
	eventually(t, "name released", func() bool { return r.holds() == 0 })
	if size(temp+".part") != have {
		t.Errorf(".part %d bytes, want %d", size(temp+".part"), have)
	}
}
