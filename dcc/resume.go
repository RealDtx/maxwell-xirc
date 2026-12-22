package dcc

// DCC RESUME, to continue a partial file:
//
//	bot → us   DCC SEND   <file> <ip> <port> <size> [token]
//	us  → bot  DCC RESUME <file> <port> <position> [token]
//	bot → us   DCC ACCEPT <file> <port> <position> [token]
//
// Then the connection is made as usual and the bot sends from <position>. A
// passive offer has port 0 and a token. The ACKs we send keep counting the
// position in the file (low 32 bits), not the bytes of this session.

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// ResumeOverlap is how far before the end of a partial file a resume starts.
// Those bytes must match what is on disk, or it is not the data expected.
const ResumeOverlap = 64 << 10

// ErrResumeMismatch: what the bot sent differs from the partial file, which
// has been deleted.
var ErrResumeMismatch = errors.New("the bot's data differs from the partial download; deleted it, retry to start over")

// DCCAccept is the sender's answer to a RESUME. The file name is left out:
// bots quote it differently, and some send "file.ext" whatever the file is.
type DCCAccept struct {
	Port     int
	Position int64
	Token    string // passive offers only
}

// ResumeRequest asks the sender of offer to start at pos.
func ResumeRequest(o *DCCOffer, pos int64) string {
	name := o.Filename
	if strings.ContainsAny(name, " \t") {
		name = `"` + name + `"`
	}
	msg := fmt.Sprintf("DCC RESUME %s %d %d", name, o.Port, pos)
	if o.Passive {
		msg += " " + o.Token
	}
	return msg
}

// ParseDCCAccept parses "DCC ACCEPT <file> <port> <position> [token]", reading
// from the end because the name may contain spaces.
func ParseDCCAccept(msg string) (*DCCAccept, error) {
	invalid := fmt.Errorf("not a valid DCC ACCEPT message: %q", msg)
	rest, ok := strings.CutPrefix(msg, "DCC ACCEPT ")
	f := strings.Fields(rest)
	if !ok || len(f) < 3 {
		return nil, invalid
	}
	a := &DCCAccept{}
	if len(f) >= 4 && f[len(f)-3] == "0" { // passive: ... 0 <position> <token>
		a.Token, f = f[len(f)-1], f[:len(f)-1]
	}
	port, err := strconv.Atoi(f[len(f)-2])
	if err != nil || port < 0 || port > 65535 || (port == 0 && a.Token == "") {
		return nil, invalid
	}
	pos, err := strconv.ParseInt(f[len(f)-1], 10, 64)
	if err != nil || pos < 0 {
		return nil, invalid
	}
	a.Port, a.Position = port, pos
	return a, nil
}

// SetResume makes Start append to the .part from pos, as agreed with the
// sender. Call it before Start.
func (t *Transfer) SetResume(pos int64) {
	t.mu.Lock()
	t.resume, t.bytesReceived = pos, pos
	t.mu.Unlock()
}

// SetUnconfirmed marks a transfer whose RESUME got no answer: it starts at 0,
// but the sender may resume all the same. So the .part is only written over
// once the data has turned out to begin like it. Call it before Start.
func (t *Transfer) SetUnconfirmed() {
	t.mu.Lock()
	t.unconfirmed = true
	t.mu.Unlock()
}

// Discard is Cancel for a download the user gives up: the .part goes too.
func (t *Transfer) Discard() {
	t.mu.Lock()
	t.discard = true
	t.mu.Unlock()
	t.Cancel()
	os.Remove(t.partPath)
}
