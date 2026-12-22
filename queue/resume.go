package queue

// Resuming a partial download. A row's DestinationPath is set when its
// transfer starts and names its "<path>.part"; only one row may claim a path.

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/RealDtx/maxwell-irc/db"
	"github.com/RealDtx/maxwell-irc/dcc"
)

// resumeTimeout is how long a bot has to answer DCC RESUME before the
// transfer starts over. A var so tests can change it.
var resumeTimeout = 20 * time.Second

// resumeWait is a transfer waiting for a DCC ACCEPT.
type resumeWait struct {
	download, pos int64
	answer        chan bool // true: accepted, false: cancelled
}

// resumeKey matches an ACCEPT by server, nick and port, or the token of a
// passive offer. Not by file name: bots quote and rename it as they like.
func resumeKey(serverID int64, bot string, port int, token string) string {
	if port != 0 {
		token = ""
	}
	return fmt.Sprintf("%s:%d:%s", pendingKey(serverID, bot), port, token)
}

// acceptResume hands a bot's DCC ACCEPT to the transfer waiting for it.
func (e *Engine) acceptResume(serverID int64, bot string, a *dcc.DCCAccept) {
	e.transferMu.Lock()
	defer e.transferMu.Unlock()
	if w := e.resumes[resumeKey(serverID, bot, a.Port, a.Token)]; w != nil && w.pos == a.Position {
		select {
		case w.answer <- true:
		default:
		}
	}
}

// wakeResumeLocked ends the wait of a cancelled download. transferMu is held.
func (e *Engine) wakeResumeLocked(downloadID int64) {
	for _, w := range e.resumes {
		if w.download == downloadID {
			select {
			case w.answer <- false:
			default:
			}
		}
	}
}

// negotiateResume asks the bot to continue the .part of destPath, if there is
// one worth it. pos > 0: the bot agreed to send from there. unconfirmed: there
// is such a .part but no agreement, so it must not be thrown away blindly. It blocks, so it must not run in the event loop,
// which delivers the answer.
func (e *Engine) negotiateResume(downloadID, serverID int64, bot string, offer *dcc.DCCOffer, destPath string) (pos int64, unconfirmed bool) {
	info, err := os.Lstat(destPath + ".part")
	if err != nil || !info.Mode().IsRegular() || info.Size() <= dcc.ResumeOverlap || info.Size() >= offer.Size {
		return 0, false
	}
	w := &resumeWait{download: downloadID, pos: info.Size() - dcc.ResumeOverlap, answer: make(chan bool, 1)}
	key := resumeKey(serverID, bot, offer.Port, offer.Token)
	e.transferMu.Lock()
	e.resumes[key] = w
	e.transferMu.Unlock()
	defer func() {
		e.transferMu.Lock()
		if e.resumes[key] == w {
			delete(e.resumes, key)
		}
		e.transferMu.Unlock()
	}()
	// A Cancel before the registration found no wait to end. It writes the
	// status first, so it is visible here.
	if dl, err := e.store.GetDownload(downloadID); err != nil || dl.Status != "downloading" {
		return 0, false
	}
	if err := e.sendCTCP(serverID, bot, dcc.ResumeRequest(offer, w.pos)); err != nil {
		log.Printf("download %d: DCC RESUME: %v", downloadID, err)
		return 0, true
	}
	select {
	case ok := <-w.answer:
		if ok {
			log.Printf("download %d: resuming at byte %d", downloadID, w.pos)
			return w.pos, false
		}
		return 0, false
	case <-time.After(resumeTimeout):
		log.Printf("download %d: no DCC ACCEPT from %s, starting over", downloadID, bot)
	case <-e.stopCh:
	}
	return 0, true
}

// claimTempPath picks and holds the temp path of a new transfer: the row's
// previous one if its partial file can be continued, else a free one. have is
// the size of that partial file.
func (e *Engine) claimTempPath(prevPath string, prevSize int64, offer *dcc.DCCOffer, tempDir string) (destPath string, have int64) {
	e.transferMu.Lock()
	defer e.transferMu.Unlock()
	destPath = prevPath
	have, ok := partialSize(prevPath, prevSize, offer, tempDir)
	if !ok {
		destPath = e.uniqueDestPathLocked(offer.Filename, tempDir)
	}
	e.activeDestPaths[filepath.Base(destPath)]++
	return destPath, have
}

// partialSize reports how much of offer is in the .part at path, a row's
// previous temp path. Only that row's own partial file counts: directly in
// temp_dir, of an offer with the same name and size, with no finished file
// beside it.
func partialSize(path string, prevSize int64, offer *dcc.DCCOffer, tempDir string) (int64, bool) {
	if path == "" || filepath.Dir(path) != filepath.Clean(tempDir) || prevSize != offer.Size ||
		!isTempName(filepath.Base(path), offer.Filename) {
		return 0, false
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return 0, false
	}
	info, err := os.Lstat(path + ".part")
	if err != nil || !info.Mode().IsRegular() {
		return 0, false
	}
	return info.Size(), true
}

// isTempName reports whether name is filename or a numbered variant of it, as
// uniqueDestPathLocked makes them.
func isTempName(name, filename string) bool {
	if name == filename {
		return true
	}
	ext := filepath.Ext(filename)
	rest, ok := strings.CutPrefix(name, strings.TrimSuffix(filename, ext)+".")
	number, ok2 := strings.CutSuffix(rest, ext)
	_, err := strconv.Atoi(number)
	return ok && ok2 && err == nil
}

// takeOverPath makes download id the only one claiming the temp path, so that
// no row can ever resume or delete another one's partial file.
func (e *Engine) takeOverPath(id int64, path string) {
	rows, err := e.store.GetDownloads("")
	if err != nil {
		log.Printf("download %d: looking for other claims on %s: %v", id, path, err)
		return
	}
	for _, other := range rows {
		if other.ID == id || other.DestinationPath != path {
			continue
		}
		err := e.queue.Update(other.ID, func(dl *db.Download) bool {
			// A finished file waiting in temp_dir is not up for grabs.
			if dl.DestinationPath != path || dl.Status == "processing" || dl.Status == "conflict" {
				return false
			}
			dl.DestinationPath = ""
			return true
		})
		if err != nil && !errors.Is(err, ErrStatus) {
			log.Printf("download %d: releasing %s: %v", other.ID, path, err)
		}
	}
}

// ircCTCP is the default sendCTCP.
func (e *Engine) ircCTCP(serverID int64, nick, payload string) error {
	if e.ircMgr != nil {
		if conn := e.ircMgr.GetConnection(serverID); conn != nil {
			return conn.SendCTCP(nick, payload)
		}
	}
	return fmt.Errorf("no IRC connection for server %d", serverID)
}
