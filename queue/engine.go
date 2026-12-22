package queue

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/RealDtx/maxwell-irc/config"
	"github.com/RealDtx/maxwell-irc/db"
	"github.com/RealDtx/maxwell-irc/dcc"
	"github.com/RealDtx/maxwell-irc/fscheck"
	"github.com/RealDtx/maxwell-irc/irc"
	"github.com/RealDtx/maxwell-irc/library"
	"github.com/RealDtx/maxwell-irc/routing"
)

type PendingRequest struct {
	DownloadID int64
	ServerID   int64
	BotNick    string
	CreatedAt  time.Time
	PackNumber int
	// SSL: the realm's dcc_ssl mode; SSLAsked: we sent "xdcc ssend" and
	// haven't fallen back yet; Answered: the bot has said anything since.
	SSLMode  string
	SSLAsked bool
	Answered bool
}

// sslNoAnswerFallback is how long an "xdcc ssend" may go unanswered before
// we assume the bot silently ignores the command and fall back to plain.
// Bots answer within a second or two; the margin covers IRC flood
// throttling. It only applies once per bot: the answer is persisted.
// ponytail: fixed; raise it if slow bots get a duplicate plain request.
var sslNoAnswerFallback = 8 * time.Second

// sslAdvertRe matches a bot advertising SSL in its notices, e.g.
// "** Sending you pack #7 (…) - (resume+ssl supported)".
var sslAdvertRe = regexp.MustCompile(`(?i)\bssl supported\b`)

// sslUnsupportedRe matches a bot's reply to an "xdcc ssend" it doesn't know.
var sslUnsupportedRe = regexp.MustCompile(`(?i)\b(invalid|unknown|unrecogni[sz]ed|not supported|unsupported|not available|disabled|not enabled|try "?/msg)\b`)

// pendingRequestTimeout is how long a dispatched XDCC request may wait for a
// DCC SEND before the download is failed and the pending slot freed. Bots
// legitimately queue requests when their slots are full, so this is generous.
// ponytail: fixed 1h; make configurable if a realm's bots queue longer.
const pendingRequestTimeout = time.Hour

type Engine struct {
	mu              sync.RWMutex
	wg              sync.WaitGroup
	queue           *Queue
	store           db.Store
	bus             *irc.EventBus
	ircMgr          *irc.Manager
	storage         config.StorageConfig
	library         *library.Manager
	eventCh         <-chan irc.Event
	stopCh          chan struct{}
	pendingByBot    map[string]*PendingRequest // key: "serverID:botNick"
	maxConcurrent   int
	keepMismatch    bool       // downloads.on_mismatch == "keep"
	conflictPolicy  string     // downloads.on_conflict
	passivePorts    string     // downloads.passive_ports; "" = passive DCC off
	publicIP        string     // downloads.public_ip; "" = auto-detect
	pumpMu          sync.Mutex // serializes TryDispatchQueued
	placeMu         sync.Mutex // see moveFinished
	transferMu      sync.Mutex
	activeTransfers map[int64]*dcc.Transfer
	activeDestPaths map[string]int // base filenames of temp files in use, counted
	cancels         map[int64]int  // Cancel calls per download, see cancelCount
	// resumes holds the transfers waiting for a DCC ACCEPT, see resumeKey.
	// Guarded by transferMu.
	resumes  map[string]*resumeWait
	sendCTCP func(serverID int64, nick, payload string) error // a field so tests can play the bot
}

func NewEngine(store db.Store, bus *irc.EventBus, ircMgr *irc.Manager, storageCfg *config.StorageConfig, maxConcurrent int) *Engine {
	e := &Engine{
		queue:           New(store),
		maxConcurrent:   maxConcurrent,
		store:           store,
		bus:             bus,
		ircMgr:          ircMgr,
		stopCh:          make(chan struct{}),
		pendingByBot:    make(map[string]*PendingRequest),
		activeTransfers: make(map[int64]*dcc.Transfer),
		activeDestPaths: make(map[string]int),
		cancels:         make(map[int64]int),
		resumes:         make(map[string]*resumeWait),
	}
	e.sendCTCP = e.ircCTCP
	if storageCfg != nil {
		e.storage = *storageCfg
	}
	return e
}

// runtime returns the live storage settings and concurrency limit.
func (e *Engine) runtime() (config.StorageConfig, int) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.storage, e.maxConcurrent
}

// SetRuntime changes storage dirs, the free-space floor and the concurrency
// limit live. A transfer already running keeps the temp path it started
// with, but its final destination is resolved at finish time via
// downloadsDir(), so it lands under the new downloads dir if this changes
// mid-transfer.
func (e *Engine) SetRuntime(downloadsDir, tempDir, minFreeSpace string, maxConcurrent int) {
	e.mu.Lock()
	e.storage.DownloadsDir, e.storage.TempDir, e.storage.MinFreeSpace = downloadsDir, tempDir, minFreeSpace
	e.maxConcurrent = maxConcurrent
	e.mu.Unlock()
	go e.TryDispatchQueued() // a raised limit may free slots for waiting downloads
}

// SetMismatchPolicy sets what happens to a pack whose offered filename differs
// from the expected one: "keep" downloads it unsorted, anything else skips it.
func (e *Engine) SetMismatchPolicy(policy string) {
	e.mu.Lock()
	e.keepMismatch = policy == "keep"
	e.mu.Unlock()
}

// SetPassive configures passive (reverse) DCC: the port range we listen on
// ("" disables it) and the public IP sent to bots ("" = auto-detect).
func (e *Engine) SetPassive(ports, publicIP string) {
	e.mu.Lock()
	e.passivePorts, e.publicIP = ports, publicIP
	e.mu.Unlock()
}

// Cancel cancels a download: the bot is told, a waiting request or running
// transfer is dropped and its partial file deleted. The status is written
// first, under the pump's lock, so the pack can't be requested again once its
// pending slot is free. A refused cancel (ErrStatus) touches neither the bot
// nor the transfer.
func (e *Engine) Cancel(downloadID int64) error {
	e.pumpMu.Lock()
	was, file, err := e.queue.cancel(downloadID)
	var pending *PendingRequest
	if err == nil {
		pending = e.takePending(downloadID)
	}
	e.pumpMu.Unlock()
	if err != nil {
		return err
	}
	if file != "" {
		if was != "conflict" { // else it is the finished file, waiting for a decision
			file += ".part"
		}
		if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
			log.Printf("download %d: removing %s: %v", downloadID, file, err)
		}
	}

	e.transferMu.Lock()
	e.cancels[downloadID]++
	e.wakeResumeLocked(downloadID)
	tr := e.activeTransfers[downloadID]
	e.transferMu.Unlock()
	if pending != nil {
		e.withdrawRequest(pending)
	} else if was == "downloading" || (tr != nil && was != "conflict") {
		// (A waiting download's transfer is over, even if not unregistered
		// yet: the bot may be sending us the next pack by now.)
		// The bot already offered the file: XDCC REMOVE no longer applies,
		// and without XDCC CANCEL it holds the offer open until its own
		// 180 s timeout ("You already requested that pack" meanwhile).
		if dl, err := e.store.GetDownload(downloadID); err == nil {
			e.cancelAtBot(dl.ServerID, dl.BotNick)
		}
	}
	if tr != nil {
		tr.Discard()
	}
	return nil
}

// cancelCount changes with every cancel of a download. Unlike the status, it
// still shows a cancel after a retry has queued the download again.
func (e *Engine) cancelCount(downloadID int64) int {
	e.transferMu.Lock()
	defer e.transferMu.Unlock()
	return e.cancels[downloadID]
}

// takePending removes and returns the pending request of a download, if any.
func (e *Engine) takePending(downloadID int64) *PendingRequest {
	e.mu.Lock()
	defer e.mu.Unlock()
	for key, p := range e.pendingByBot {
		if p.DownloadID == downloadID {
			delete(e.pendingByBot, key)
			return p
		}
	}
	return nil
}

// SetConflictPolicy sets what happens when a finished file's name is already
// taken: "overwrite", "keep_both", anything else asks the user.
func (e *Engine) SetConflictPolicy(policy string) {
	e.mu.Lock()
	e.conflictPolicy = policy
	e.mu.Unlock()
}

// ErrStopping is returned for work that can't start during shutdown.
var ErrStopping = errors.New("shutting down")

// ResolveConflict places a file waiting in "conflict": action is "overwrite"
// or "keep_both". Anything but a waiting row gives ErrStatus. The move runs in
// the background.
func (e *Engine) ResolveConflict(id int64, action string) error {
	if action != "overwrite" && action != "keep_both" {
		return fmt.Errorf("unknown action %q", action)
	}
	if !e.addWork() {
		return ErrStopping
	}
	var src, shown string
	if err := e.queue.Update(id, func(dl *db.Download) bool {
		if dl.Status != "conflict" {
			return false
		}
		src, shown = dl.DestinationPath, dl.ErrorMessage
		dl.Status, dl.ErrorMessage = "processing", ""
		return true
	}); err != nil {
		e.wg.Done()
		return err
	}
	e.placeInBackground(id, src, action, shown)
	return nil
}

// addWork registers work that Stop has to wait for; false once Stop has begun.
func (e *Engine) addWork() bool {
	e.transferMu.Lock() // Stop takes it between closing stopCh and waiting
	defer e.transferMu.Unlock()
	select {
	case <-e.stopCh:
		return false
	default:
	}
	e.wg.Add(1)
	return true
}

// placeInBackground places a file that isn't part of a running transfer. The
// caller has registered the work with e.wg.
func (e *Engine) placeInBackground(id int64, src, policy, shown string) {
	// Keep the temp name from a new transfer until the row is settled.
	name := filepath.Base(src)
	e.transferMu.Lock()
	e.activeDestPaths[name]++
	e.transferMu.Unlock()
	go func() {
		defer e.wg.Done()
		defer e.releaseName(name)
		e.publishMoving(id)
		e.placeFile(id, src, policy, true, shown)
	}()
}

// releaseName gives up one hold on a temp file name.
func (e *Engine) releaseName(name string) {
	e.transferMu.Lock()
	defer e.transferMu.Unlock()
	if e.activeDestPaths[name]--; e.activeDestPaths[name] <= 0 {
		delete(e.activeDestPaths, name)
	}
}

func (e *Engine) publishMoving(id int64) {
	e.bus.Publish(irc.Event{
		Type: irc.EventDownloadStatus,
		Data: map[string]interface{}{"download_id": id, "status": "processing", "phase": "moving"},
	})
}

// finishInterrupted places the files an unclean shutdown left in temp_dir. It
// always asks about a name that is taken: a choice made just before the
// shutdown isn't known any more, and nothing may be overwritten on a guess.
func (e *Engine) finishInterrupted() {
	downloads, err := e.store.GetDownloads("processing")
	if err != nil {
		log.Printf("warning: listing interrupted downloads: %v", err)
		return
	}
	for _, dl := range downloads {
		e.wg.Add(1)
		e.placeInBackground(dl.ID, dl.DestinationPath, "ask", "")
	}
}

func (e *Engine) Queue() *Queue {
	return e.queue
}

// SetLibrary wires the library manager in — set once at startup, before
// Start(), so no locking is needed to read it from runTransfer.
func (e *Engine) SetLibrary(m *library.Manager) {
	e.library = m
}

func (e *Engine) Start() {
	if err := e.queue.RequeueInterrupted(); err != nil {
		log.Printf("warning: failed to requeue interrupted downloads: %v", err)
	}
	e.finishInterrupted()
	e.wg.Add(1)                                      // the loop starts transfers: Stop must not return while it runs
	e.eventCh = e.bus.Subscribe(irc.EventIRCMessage) // it must not lose offers to progress events
	go e.loop()
}

func (e *Engine) Stop() {
	close(e.stopCh)
	e.bus.Unsubscribe(e.eventCh)
	// Interrupted rows stay "downloading"; RequeueInterrupted picks them up.
	// A transfer not registered yet sees stopCh closed in runTransfer.
	e.transferMu.Lock()
	for _, tr := range e.activeTransfers {
		tr.Cancel()
	}
	e.transferMu.Unlock()
	e.wg.Wait()
}

// stopping reports whether Stop has begun.
func (e *Engine) stopping() bool {
	select {
	case <-e.stopCh:
		return true
	default:
		return false
	}
}

func pendingKey(serverID int64, botNick string) string {
	return fmt.Sprintf("%d:%s", serverID, strings.ToLower(botNick)) // IRC nicks are case-insensitive
}

func (e *Engine) RegisterPendingRequest(downloadID, serverID int64, botNick string) {
	e.mu.Lock()
	e.pendingByBot[pendingKey(serverID, botNick)] = &PendingRequest{
		DownloadID: downloadID,
		ServerID:   serverID,
		BotNick:    botNick,
		CreatedAt:  time.Now(),
	}
	e.mu.Unlock()
}

// expirePendingRequests fails downloads whose XDCC request never got a DCC
// SEND within pendingRequestTimeout, freeing the per-bot pending slot.
func (e *Engine) expirePendingRequests() {
	now := time.Now()
	var expired []*PendingRequest
	e.mu.Lock()
	for key, pending := range e.pendingByBot {
		if now.Sub(pending.CreatedAt) > pendingRequestTimeout {
			delete(e.pendingByBot, key)
			expired = append(expired, pending)
		}
	}
	e.mu.Unlock()

	for _, pending := range expired {
		e.withdrawRequest(pending)
		msg := fmt.Sprintf("no response from bot %s within %s", pending.BotNick, pendingRequestTimeout)
		log.Printf("expiring pending XDCC request for download %d: %s", pending.DownloadID, msg)
		e.failDownload(pending.DownloadID, msg)
		e.bus.Publish(irc.Event{
			Type:     irc.EventNotification,
			ServerID: pending.ServerID,
			Data: map[string]string{
				"severity": "warning",
				"message":  fmt.Sprintf("Download timed out: %s", msg),
			},
		})
	}
}

// withdrawRequest asks the bot to drop an abandoned request (best-effort).
// Otherwise the bot may serve it later, while we wait for a different pack.
func (e *Engine) withdrawRequest(p *PendingRequest) {
	if e.ircMgr == nil {
		return
	}
	dl, err := e.store.GetDownload(p.DownloadID)
	if err != nil || dl.PackNumber <= 0 {
		return
	}
	if conn := e.ircMgr.GetConnection(p.ServerID); conn != nil {
		if err := conn.RemovePack(p.BotNick, dl.PackNumber); err != nil {
			log.Printf("failed to withdraw %s pack %d: %v", p.BotNick, dl.PackNumber, err)
		}
	}
}

// cancelAtBot aborts the bot's offer or running transfer to us (best-effort).
func (e *Engine) cancelAtBot(serverID int64, bot string) {
	if e.ircMgr == nil {
		return
	}
	if conn := e.ircMgr.GetConnection(serverID); conn != nil {
		if err := conn.CancelTransfer(bot); err != nil {
			log.Printf("failed to send XDCC CANCEL to %s: %v", bot, err)
		}
	}
}

// RequestQueueStatus asks the download's bot for its queue position
// (XDCC QUEUE); the reply arrives as a notice from the bot.
func (e *Engine) RequestQueueStatus(downloadID int64) error {
	dl, err := e.store.GetDownload(downloadID)
	if err != nil || dl == nil {
		return fmt.Errorf("download %d not found", downloadID)
	}
	if e.ircMgr == nil {
		return fmt.Errorf("no IRC manager configured")
	}
	conn := e.ircMgr.GetConnection(dl.ServerID)
	if conn == nil {
		return fmt.Errorf("no IRC connection for server %d", dl.ServerID)
	}
	return conn.QueueStatus(dl.BotNick)
}

func (e *Engine) GetPendingRequest(serverID int64, botNick string) *PendingRequest {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.pendingByBot[pendingKey(serverID, botNick)]
}

// Dispatch sends the XDCC request for a queued download and registers it as pending.
// If the IRC connection is not available, the download remains "queued" for manual retry.
func (e *Engine) Dispatch(dl *db.Download) error {
	if e.ircMgr == nil {
		return fmt.Errorf("no IRC manager configured")
	}
	conn := e.ircMgr.GetConnection(dl.ServerID)
	if conn == nil {
		return fmt.Errorf("no IRC connection for server %d", dl.ServerID)
	}

	mode := e.realmSSLMode(dl.ServerID, dl.Channel)
	key := pendingKey(dl.ServerID, dl.BotNick)
	askSSL := mode == "require"
	if mode == "" {
		ssl, known, _ := e.store.GetBotSSL(dl.ServerID, dl.BotNick)
		askSSL = ssl || !known // unknown bots are asked for SSL
	}

	// Register before sending to avoid race if bot responds immediately.
	e.RegisterPendingRequest(dl.ID, dl.ServerID, dl.BotNick)
	e.mu.Lock()
	if p := e.pendingByBot[key]; p != nil {
		p.PackNumber, p.SSLMode, p.SSLAsked = dl.PackNumber, mode, askSSL
	}
	e.mu.Unlock()
	if err := conn.RequestPack(dl.BotNick, dl.PackNumber, askSSL); err != nil {
		e.mu.Lock()
		delete(e.pendingByBot, pendingKey(dl.ServerID, dl.BotNick))
		e.mu.Unlock()
		return err
	}
	if askSSL {
		e.mu.RLock()
		p := e.pendingByBot[key]
		e.mu.RUnlock()
		time.AfterFunc(sslNoAnswerFallback, func() { e.sslCheckSilent(p) })
	}
	return nil
}

// realmSSLMode returns the dcc_ssl setting of the realm owning channel
// ("" = SSL with plain fallback, the default).
func (e *Engine) realmSSLMode(serverID int64, channel string) string {
	realms, err := e.store.GetRealms(serverID)
	if err != nil {
		return ""
	}
	for _, r := range realms {
		if strings.EqualFold(r.Name, channel) || strings.EqualFold(r.DownloadChannel, channel) {
			return r.DCCSSL
		}
	}
	return ""
}

// sslBotReply handles a bot's private notice/message while an "xdcc ssend"
// is pending: a "don't know that" answer falls back to plain DCC (or fails
// the download when the realm requires SSL).
func (e *Engine) sslBotReply(serverID int64, bot, message string) {
	key := pendingKey(serverID, bot)
	e.mu.Lock()
	p := e.pendingByBot[key]
	if p != nil {
		p.Answered = true
	}
	ask := p != nil && p.SSLAsked && sslUnsupportedRe.MatchString(message)
	e.mu.Unlock()
	if ask {
		e.sslFallback(p, "bot answered: "+message)
	} else if sslAdvertRe.MatchString(message) {
		e.rememberBotSSL(serverID, bot, true)
	}
}

func (e *Engine) rememberBotSSL(serverID int64, bot string, ssl bool) {
	if err := e.store.SetBotSSL(serverID, bot, ssl); err != nil {
		log.Printf("saving SSL support of %s: %v", bot, err)
	}
}

// sslFallback re-requests the pack without SSL, or fails it when the realm
// requires SSL. reason is shown in the log / error.
func (e *Engine) sslFallback(p *PendingRequest, reason string) {
	key := pendingKey(p.ServerID, p.BotNick)
	e.mu.Lock()
	if e.pendingByBot[key] != p || !p.SSLAsked {
		e.mu.Unlock()
		return // already answered, cancelled or fallen back
	}
	p.SSLAsked = false
	require := p.SSLMode == "require"
	if require {
		delete(e.pendingByBot, key)
	}
	e.mu.Unlock()
	e.rememberBotSSL(p.ServerID, p.BotNick, false)

	if require {
		msg := fmt.Sprintf("Bot %s doesn't support SSL transfers and this realm requires SSL (%s)", p.BotNick, reason)
		e.withdrawRequest(p)
		e.failDownload(p.DownloadID, msg)
		return
	}
	log.Printf("download %d: no SSL from %s (%s), requesting plain DCC", p.DownloadID, p.BotNick, reason)
	if conn := e.ircMgr.GetConnection(p.ServerID); conn != nil {
		if err := conn.RequestPack(p.BotNick, p.PackNumber, false); err != nil {
			log.Printf("download %d: plain re-request failed: %v", p.DownloadID, err)
		}
	}
}

// sslCheckSilent falls back when the bot hasn't said a word since our
// "xdcc ssend" — some bots ignore unknown commands silently.
func (e *Engine) sslCheckSilent(p *PendingRequest) {
	if p == nil {
		return
	}
	e.mu.RLock()
	silent := p.SSLAsked && !p.Answered
	e.mu.RUnlock()
	if silent {
		e.sslFallback(p, "no answer to xdcc ssend")
	}
}

// selectDispatchable returns the queued downloads to dispatch now, oldest
// first. Capacity is maxConcurrent minus inFlight (active transfers plus
// pending XDCC requests), and each bot gets at most one in-flight request.
// queued is expected newest-first (as GetDownloads returns it); busy is
// keyed by pendingKey(serverID, botNick) and is extended in place.
func selectDispatchable(queued []db.Download, busy map[string]bool, inFlight, maxConcurrent int) []*db.Download {
	var out []*db.Download
	for i := len(queued) - 1; i >= 0 && inFlight < maxConcurrent; i-- {
		dl := queued[i]
		key := pendingKey(dl.ServerID, dl.BotNick)
		if busy[key] {
			continue
		}
		busy[key] = true
		inFlight++
		out = append(out, &dl)
	}
	return out
}

// TryDispatchQueued sends XDCC requests for queued downloads while capacity
// allows. It is called whenever a slot may have freed (transfer finished,
// download cancelled/retried/requested) and from the minute sweep as a
// safety net. Downloads whose dispatch fails (e.g. IRC not connected) stay
// "queued" and are retried by the next pump.
func (e *Engine) TryDispatchQueued() {
	// IRC is still up while we stop: don't request what nobody will receive.
	if e.ircMgr == nil || e.stopping() {
		return
	}
	e.pumpMu.Lock()
	defer e.pumpMu.Unlock()

	_, maxConcurrent := e.runtime()

	e.mu.Lock()
	busy := make(map[string]bool, len(e.pendingByBot))
	for key := range e.pendingByBot {
		busy[key] = true
	}
	e.mu.Unlock()
	inFlight := len(busy)

	active, err := e.store.GetDownloads("downloading")
	if err != nil {
		log.Printf("queue pump: listing active downloads: %v", err)
		return
	}
	for _, dl := range active {
		key := pendingKey(dl.ServerID, dl.BotNick)
		if !busy[key] {
			busy[key] = true
			inFlight++
		}
	}
	if inFlight >= maxConcurrent {
		return
	}

	queued, err := e.store.GetDownloads("queued")
	if err != nil {
		log.Printf("queue pump: listing queued downloads: %v", err)
		return
	}

	for _, dl := range selectDispatchable(queued, busy, inFlight, maxConcurrent) {
		if err := e.Dispatch(dl); err != nil {
			log.Printf("queue pump: dispatch download %d (%s pack %d): %v",
				dl.ID, dl.BotNick, dl.PackNumber, err)
		}
	}
}

func (e *Engine) loop() {
	defer e.wg.Done()
	sweep := time.NewTicker(time.Minute)
	defer sweep.Stop()
	for {
		select {
		case <-e.stopCh:
			return
		case <-sweep.C:
			e.expirePendingRequests()
			// Safety-net pump: catches slots freed by paths without an
			// explicit pump call and downloads queued while IRC was down.
			e.TryDispatchQueued()
		case ev, ok := <-e.eventCh:
			if !ok {
				return
			}
			if ev.Type == irc.EventIRCMessage {
				e.handleMessage(ev)
			}
		}
	}
}

func (e *Engine) handleMessage(ev irc.Event) {
	data, ok := ev.Data.(map[string]string)
	if !ok {
		return
	}

	if data["type"] == "refused" {
		e.failRefused(ev.ServerID, ev.Channel, data["message"])
		return
	}
	if data["type"] != "ctcp" {
		// Check for passive DCC hint messages from bots
		if data["type"] == "notice" || data["type"] == "privmsg" {
			e.sslBotReply(ev.ServerID, ev.Nick, data["message"])
			e.checkBotHintMessage(ev.ServerID, ev.Nick, data["message"])
		}
		return
	}

	msg := data["message"]
	if accept, err := dcc.ParseDCCAccept(msg); err == nil {
		e.acceptResume(ev.ServerID, ev.Nick, accept)
		return
	}
	offer, err := dcc.ParseDCCSend(msg)
	if err != nil {
		return // Not a DCC SEND, ignore
	}

	// Atomic read-and-remove from pending
	e.mu.Lock()
	key := pendingKey(ev.ServerID, ev.Nick)
	pending := e.pendingByBot[key]
	if pending != nil {
		delete(e.pendingByBot, key)
	}
	e.mu.Unlock()

	if pending == nil {
		log.Printf("received unexpected DCC SEND from %s — no pending request", ev.Nick)
		return
	}

	// We asked for SSL but the bot offers plain DCC: it can't do SSL.
	if !offer.SSL && pending.SSLMode == "require" {
		e.cancelAtBot(pending.ServerID, ev.Nick)
		e.failDownload(pending.DownloadID, fmt.Sprintf("Bot %s offered an unencrypted transfer; this realm requires SSL", ev.Nick))
		return
	}
	if !offer.SSL && pending.SSLAsked {
		e.rememberBotSSL(pending.ServerID, ev.Nick, false)
		log.Printf("download %d: %s answered xdcc ssend with plain DCC", pending.DownloadID, ev.Nick)
	}
	if offer.SSL {
		e.rememberBotSSL(pending.ServerID, ev.Nick, true)
	}

	// Passive DCC needs a forwarded port range; without one, ask the user.
	e.mu.RLock()
	passivePorts := e.passivePorts
	e.mu.RUnlock()
	if offer.Passive && passivePorts == "" {
		log.Printf("passive DCC from %s — marking needs_action", ev.Nick)
		e.queue.MarkNeedsAction(pending.DownloadID, "Bot requires passive DCC. Set a passive DCC port range in Settings → System and forward it on your router.")
		e.bus.Publish(irc.Event{
			Type:     irc.EventNotification,
			ServerID: ev.ServerID,
			Data: map[string]string{
				"severity":    "action",
				"message":     fmt.Sprintf("Bot %s requires passive DCC — set a passive port range in Settings → System", ev.Nick),
				"download_id": fmt.Sprintf("%d", pending.DownloadID),
			},
		})
		return
	}

	// Update download with actual filename, size, and status from offer
	dl, err := e.store.GetDownload(pending.DownloadID)
	if err != nil {
		log.Printf("failed to get download %d: %v", pending.DownloadID, err)
		return
	}
	// The SEND is matched by bot only. A bot serving an older request first
	// (timed out, retried, or from before a restart) would otherwise land
	// under the wrong download.
	if dl.Filename != "" && !sameFilename(dl.Filename, offer.Filename) {
		other, err := e.downloadForOffer(dl, offer.Filename)
		if err != nil {
			log.Printf("failed to look up download for offer %q: %v", offer.Filename, err)
		}
		if other != nil {
			// Keep waiting for the pack we actually asked for.
			e.mu.Lock()
			if e.pendingByBot[key] == nil {
				e.pendingByBot[key] = pending
			}
			e.mu.Unlock()
			// A Cancel while the request was out of the map found nothing to
			// withdraw. It writes the status first, so it is visible here.
			if cur, err := e.store.GetDownload(pending.DownloadID); err == nil && cur.Status == "cancelled" {
				if p := e.takePending(pending.DownloadID); p != nil {
					e.withdrawRequest(p)
				}
			}
			if other.Status == "cancelled" {
				log.Printf("ignoring DCC SEND of cancelled %q from %s", offer.Filename, ev.Nick)
				e.TryDispatchQueued()
				return
			}
			log.Printf("DCC SEND %q from %s belongs to download %d, not %d", offer.Filename, ev.Nick, other.ID, dl.ID)
			dl = other
		} else {
			e.bus.Publish(irc.Event{
				Type:     irc.EventNotification,
				ServerID: ev.ServerID,
				Data: map[string]string{
					"severity":    "warning",
					"message":     fmt.Sprintf("Bot %s sent %q for pack %d instead of %q — the pack list was outdated", ev.Nick, offer.Filename, dl.PackNumber, dl.Filename),
					"download_id": fmt.Sprintf("%d", dl.ID),
				},
			})
		}
	}

	// A genuine mismatch (no other download wants this file): remember what
	// we expected so the row can be flagged, then either skip or keep it.
	if dl.Filename != "" && !sameFilename(dl.Filename, offer.Filename) {
		dl.ExpectedFilename = dl.Filename
	}

	// Reconcile the file index with reality: the bot's offer is authoritative
	// for what this pack actually contains. The upsert also evicts any stale
	// entry that mapped this bot+pack to a different (expected) filename.
	if dl.PackNumber > 0 {
		if err := e.store.UpsertIndexedFile(&db.IndexedFile{
			ServerID:   dl.ServerID,
			Channel:    dl.Channel,
			BotNick:    ev.Nick,
			PackNumber: &dl.PackNumber,
			Filename:   offer.Filename,
			Filesize:   humanSizePtr(offer.Size),
			RawLine:    msg,
		}); err != nil {
			log.Printf("failed to reconcile index for %s pack %d: %v", ev.Nick, dl.PackNumber, err)
		}
	}

	prevPath, prevSize := dl.DestinationPath, dl.Filesize // of an earlier attempt
	dl.Filename = offer.Filename
	dl.Filesize = offer.Size
	e.mu.RLock()
	keepMismatch := e.keepMismatch
	e.mu.RUnlock()
	if dl.ExpectedFilename != "" && !keepMismatch {
		// The transfer never starts, so there's nothing to delete; the bot's
		// offer simply times out.
		e.cancelAtBot(dl.ServerID, ev.Nick)
		msg := fmt.Sprintf("Filename mismatch — expected %q, bot sent %q; not downloaded", dl.ExpectedFilename, offer.Filename)
		offered := *dl
		if err := e.queue.Update(dl.ID, func(cur *db.Download) bool {
			if cur.Status == "cancelled" {
				return false
			}
			cur.Filename, cur.Filesize, cur.ExpectedFilename = offered.Filename, offered.Filesize, offered.ExpectedFilename
			cur.Status, cur.ErrorMessage = "failed", msg
			return true
		}); err != nil {
			log.Printf("failed to mark download %d mismatched: %v", dl.ID, err)
		} else {
			e.publishFailed(dl.ID, msg)
		}
		e.TryDispatchQueued()
		return
	}
	st, _ := e.runtime()
	destPath, have := e.claimTempPath(prevPath, prevSize, offer, st.TempDir)
	release := func() { e.releaseName(filepath.Base(destPath)) }
	offered, startedAt := *dl, time.Now()
	// Read before the row is written: a cancel from here on either refuses that
	// write or changes the count, even if a retry follows it.
	cancels := e.cancelCount(dl.ID)
	if err := e.queue.Update(dl.ID, func(cur *db.Download) bool {
		if cur.Status == "cancelled" { // cancelled while the offer was in flight
			return false
		}
		cur.Filename, cur.Filesize, cur.ExpectedFilename = offered.Filename, offered.Filesize, offered.ExpectedFilename
		cur.Status, cur.ErrorMessage = "downloading", ""
		cur.SSL, cur.StartedAt = offer.SSL, &startedAt
		cur.DestinationPath = destPath
		return true
	}); errors.Is(err, ErrStatus) {
		release()
		log.Printf("ignoring offer for download %d: %v", dl.ID, err)
		e.cancelAtBot(dl.ServerID, ev.Nick)
		e.TryDispatchQueued()
		return
	} else if err != nil {
		release()
		e.cancelAtBot(dl.ServerID, ev.Nick)
		e.failDownload(dl.ID, "saving the offer failed: "+err.Error())
		return
	}
	e.takeOverPath(dl.ID, destPath)
	if prevPath != "" && prevPath != destPath { // nothing will resume it now
		os.Remove(prevPath + ".part")
	}

	// Check disk space
	if err := os.MkdirAll(st.TempDir, 0755); err != nil {
		release()
		e.cancelAtBot(dl.ServerID, ev.Nick)
		e.failDownload(dl.ID, "failed to create temp dir: "+err.Error())
		return
	}

	if err := checkSpace(st.TempDir, st.DownloadsDir, offer.Size, have, st.MinFreeSpace); err != nil {
		release()
		e.cancelAtBot(dl.ServerID, ev.Nick)
		e.failDownload(dl.ID, err.Error())
		e.bus.Publish(irc.Event{
			Type: irc.EventNotification,
			Data: map[string]string{
				"severity": "critical",
				"message":  fmt.Sprintf("Insufficient disk space for %s: %v", offer.Filename, err),
			},
		})
		return
	}

	// Start transfer in goroutine
	e.wg.Add(1)
	go e.startTransfer(dl, ev.Nick, offer, destPath, passivePorts, cancels)
}

// startTransfer runs off the event loop: negotiating a resume or answering a
// passive offer can block for seconds, and messages arriving meanwhile must
// not be lost (the DCC ACCEPT is one of them).
func (e *Engine) startTransfer(dl *db.Download, bot string, offer *dcc.DCCOffer, destPath string, passivePorts string, cancels int) {
	defer e.wg.Done()
	name := filepath.Base(destPath)
	// abandoned gives up if the download was cancelled, or we are shutting
	// down, while we were getting ready.
	abandoned := func() bool {
		select {
		case <-e.stopCh:
			e.releaseName(name)
			return true
		default:
		}
		if e.cancelCount(dl.ID) == cancels {
			return false
		}
		e.releaseName(name)
		e.TryDispatchQueued()
		return true
	}

	// A retry may reuse the path while the previous attempt is still closing.
	for start := time.Now(); e.holders(name) > 1; time.Sleep(10 * time.Millisecond) {
		if abandoned() {
			return
		}
		if time.Since(start) > 10*time.Second {
			e.releaseName(name)
			e.cancelAtBot(dl.ServerID, bot)
			e.failDownload(dl.ID, "the previous attempt still holds the partial file; retry")
			return
		}
	}

	pos, unconfirmed := e.negotiateResume(dl.ID, dl.ServerID, bot, offer, destPath)
	if abandoned() {
		return
	}

	var listener net.Listener
	if offer.Passive {
		l, err := e.answerPassive(dl.ServerID, bot, offer, passivePorts)
		if abandoned() {
			if l != nil {
				l.Close()
			}
			return
		}
		if err != nil {
			e.releaseName(name)
			log.Printf("download %d: %v", dl.ID, err)
			e.cancelAtBot(dl.ServerID, bot)
			e.failDownload(dl.ID, err.Error())
			return
		}
		listener = l
	}

	e.runTransfer(dl.ID, offer, destPath, listener, func(tr *dcc.Transfer) {
		if pos > 0 {
			tr.SetResume(pos)
		}
		if unconfirmed {
			tr.SetUnconfirmed()
		}
	})
}

// holders counts who holds a temp file name.
func (e *Engine) holders(name string) int {
	e.transferMu.Lock()
	defer e.transferMu.Unlock()
	return e.activeDestPaths[name]
}

// checkSpace checks temp_dir, where the data is written, and downloads_dir
// too when it is on another filesystem and so receives a copy. have is what
// temp_dir holds of the file already (a partial one to resume or overwrite).
func checkSpace(tempDir, downloadsDir string, size, have int64, minFree string) error {
	if err := dcc.CheckDiskSpace(tempDir, max(size-have, 0), minFree); err != nil {
		return err
	}
	var temp, dl syscall.Stat_t
	if syscall.Stat(tempDir, &temp) == nil && syscall.Stat(downloadsDir, &dl) == nil && temp.Dev == dl.Dev {
		return nil
	}
	return dcc.CheckDiskSpace(downloadsDir, size, minFree)
}

// uniqueDestPathLocked returns a unique destination path for filename under
// tempDir, inserting a numeric counter before the extension when the plain
// name is already in use (active transfer, finished or partial file on disk).
// tempDir is passed in (the caller's own runtime() snapshot) rather than
// read live here, so it matches the dir handleMessage just MkdirAll'd —
// a concurrent SetRuntime can't point this at a directory that doesn't
// exist yet. Must be called with transferMu held.
func (e *Engine) uniqueDestPathLocked(filename, tempDir string) string {
	ext := filepath.Ext(filename)
	base := strings.TrimSuffix(filename, ext)
	for i := 0; ; i++ {
		var name string
		if i == 0 {
			name = filename
		} else {
			name = fmt.Sprintf("%s.%d%s", base, i, ext)
		}
		candidate := filepath.Join(tempDir, name)
		if e.activeDestPaths[name] > 0 {
			continue
		}
		if _, err := os.Stat(candidate); err == nil {
			continue // final file already exists at this path
		}
		if _, err := os.Lstat(candidate + ".part"); err == nil {
			continue // another download's partial file
		}
		return candidate
	}
}

// failDownload marks a download failed, tells the UI and starts the next one.
func (e *Engine) failDownload(id int64, msg string) {
	if err := e.queue.MarkFailed(id, msg); err != nil {
		log.Printf("download %d not marked failed (%s): %v", id, msg, err)
	} else {
		e.publishFailed(id, msg)
	}
	e.TryDispatchQueued()
}

// publishFailed tells the UI a download failed. Call it only after the row
// really changed: a cancelled download stays cancelled.
func (e *Engine) publishFailed(id int64, msg string) {
	e.bus.Publish(irc.Event{
		Type: irc.EventDownloadStatus,
		Data: map[string]interface{}{"download_id": id, "status": "failed", "error": msg},
	})
}

// failRefused fails the request waiting on bot when the server refused to
// deliver our message to it — the bot will never answer.
func (e *Engine) failRefused(serverID int64, bot, reason string) {
	key := pendingKey(serverID, bot)
	e.mu.Lock()
	pending := e.pendingByBot[key]
	delete(e.pendingByBot, key)
	e.mu.Unlock()
	if pending == nil {
		return
	}
	msg := fmt.Sprintf("Server refused message to %s: %s", bot, reason)
	log.Printf("download %d: %s", pending.DownloadID, msg)
	e.failDownload(pending.DownloadID, msg)
	e.bus.Publish(irc.Event{
		Type:     irc.EventNotification,
		ServerID: serverID,
		Data:     map[string]string{"severity": "warning", "message": msg, "download_id": fmt.Sprintf("%d", pending.DownloadID)},
	})
}

// answerPassive opens a listener in the passive port range and tells the bot
// where to connect: DCC SEND <file> <our ip> <port> <size> <token>.
func (e *Engine) answerPassive(serverID int64, bot string, offer *dcc.DCCOffer, ports string) (net.Listener, error) {
	e.mu.RLock()
	override := e.publicIP
	e.mu.RUnlock()
	lo, hi, err := dcc.ParsePortRange(ports)
	if err != nil {
		return nil, fmt.Errorf("passive DCC port range: %w", err)
	}
	ip, err := dcc.PublicIPv4(override)
	if err != nil {
		return nil, err
	}
	l, port, err := dcc.ListenRange(lo, hi)
	if err != nil {
		return nil, fmt.Errorf("passive DCC: %w", err)
	}
	reply, err := dcc.PassiveReply(offer, ip, port)
	if err == nil {
		err = e.sendCTCP(serverID, bot, reply)
	}
	if err != nil {
		l.Close()
		return nil, fmt.Errorf("passive DCC: %w", err)
	}
	log.Printf("passive DCC: told %s to connect to %s:%d", bot, ip, port)
	return l, nil
}

func (e *Engine) runTransfer(downloadID int64, offer *dcc.DCCOffer, destPath string, listener net.Listener, setup ...func(*dcc.Transfer)) {
	progressCh := make(chan dcc.TransferProgress, 64)
	tr := dcc.NewTransfer(offer, destPath, progressCh)
	if listener != nil {
		tr.SetListener(listener)
	}
	for _, fn := range setup {
		fn(tr)
	}

	// Register the active transfer so CancelTransfer can reach it.
	e.transferMu.Lock()
	e.activeTransfers[downloadID] = tr
	e.transferMu.Unlock()
	// A Cancel that ran before the registration found no transfer. It writes
	// the status first, so it is visible here.
	if dl, err := e.store.GetDownload(downloadID); err == nil && dl.Status == "cancelled" {
		tr.Discard()
	}
	// The same for Stop, which closes stopCh before cancelling the others.
	select {
	case <-e.stopCh:
		tr.Cancel()
	default:
	}
	defer func() {
		e.transferMu.Lock()
		if e.activeTransfers[downloadID] == tr { // a retry may have replaced it
			delete(e.activeTransfers, downloadID)
		}
		e.transferMu.Unlock()
		// uniqueDestPathLocked gives a held name to nobody else.
		e.releaseName(filepath.Base(destPath))
		// This transfer freed a slot (completed, failed, or cancelled) —
		// start the next queued download if any.
		e.TryDispatchQueued()
	}()

	// Progress reporting goroutine
	var progressDone sync.WaitGroup
	progressDone.Add(1)
	go func() {
		defer progressDone.Done()
		var lastFlush time.Time
		for p := range progressCh {
			// Publish to WebSocket
			e.bus.Publish(irc.Event{
				Type: irc.EventDownloadProgress,
				Data: map[string]interface{}{
					"download_id":    downloadID,
					"bytes_received": p.BytesReceived,
					"total_size":     p.TotalSize,
					"speed":          p.Speed,
					"peak_speed":     p.PeakSpeed,
					"average_speed":  p.AverageSpeed,
					"percentage":     p.Percentage,
				},
			})

			// Flush to DB every 5 seconds
			if time.Since(lastFlush) >= 5*time.Second {
				e.queue.UpdateProgress(downloadID, p.BytesReceived, p.PeakSpeed, p.AverageSpeed)
				lastFlush = time.Now()
			}
		}
	}()

	err := tr.Start()
	progressDone.Wait() // drain progress before marking terminal state
	if err != nil {
		// If the transfer was cancelled, the DB is already marked "cancelled" by
		// CancelTransfer/Queue.Cancel — don't overwrite with "failed".
		if errors.Is(err, dcc.ErrCancelled) {
			log.Printf("transfer cancelled for download %d", downloadID)
			return
		}
		log.Printf("transfer failed for download %d: %v", downloadID, err)
		if markErr := e.queue.MarkFailed(downloadID, err.Error()); markErr != nil {
			log.Printf("download %d not marked failed: %v", downloadID, markErr)
			return
		}
		if dl, dlErr := e.store.GetDownload(downloadID); dlErr == nil && dl != nil {
			now := time.Now()
			stat := &db.DownloadStat{
				Filename:    dl.Filename,
				SizeBytes:   dl.Filesize,
				ServerID:    dl.ServerID,
				Channel:     dl.Channel,
				BotNick:     dl.BotNick,
				PackNumber:  dl.PackNumber,
				StartedAt:   dl.StartedAt,
				CompletedAt: &now,
				Status:      dl.Status,
				StatsOnly:   dl.StatsOnly,
			}
			if recordErr := e.store.CreateDownloadStat(stat); recordErr != nil {
				log.Printf("warning: could not record download stat: %v", recordErr)
			}
		}
		e.publishFailed(downloadID, err.Error())
		return
	}

	// The DCC transfer is done. The speeds stay on the row, for a completion
	// that may come much later.
	if err := e.queue.UpdateProgress(downloadID, tr.BytesReceived(), tr.PeakSpeed(), tr.AverageSpeed()); err != nil {
		log.Printf("download %d: saving speeds: %v", downloadID, err)
	}
	// Mark "processing" (not counted as active, so the freed slot can be reused
	// immediately) and publish it so the UI stops showing "downloading" while
	// the move/extraction run.
	if err := e.queue.MarkProcessing(downloadID, destPath); errors.Is(err, ErrStatus) {
		// Cancelled before CancelTransfer could reach this transfer.
		log.Printf("discarding %s: %v", destPath, err)
		os.Remove(destPath)
		return
	} else if err != nil {
		log.Printf("failed to mark download %d processing: %v", downloadID, err)
	}
	e.publishMoving(downloadID)
	e.TryDispatchQueued()

	e.mu.RLock()
	policy := e.conflictPolicy
	e.mu.RUnlock()
	e.placeFile(downloadID, destPath, policy, false, "")
}

// placeFile moves a finished download from temp_dir (src) to where it belongs,
// unpacks it and completes the row. policy says what to do if its name is
// taken there: "overwrite", "keep_both", anything else waits for the user.
// With keepWaiting a file that can't be moved at all goes back to waiting,
// rather than being completed while it is still in temp_dir. shown is the
// question the user answered with "overwrite": it covers that file only.
func (e *Engine) placeFile(downloadID int64, src, policy string, keepWaiting bool, shown string) {
	// destination (target_dir/auto_subdir) and extraction (auto_extract) both
	// key off this row.
	dl, err := e.store.GetDownload(downloadID)
	if err != nil { // stays "processing": the next start places it
		log.Printf("failed to load download %d for post-processing: %v", downloadID, err)
		return
	}
	if _, err := os.Lstat(src); os.IsNotExist(err) {
		e.failDownload(downloadID, "the downloaded file is gone: "+src)
		return
	}

	// Stats-only downloads never had a real file to keep: remove the temp
	// file and skip the move/extraction entirely rather than running them
	// against a path that no longer exists.
	if dl.StatsOnly {
		os.Remove(src)
		e.finishTransfer(downloadID, dl, src, "stats_only")
		return
	}

	// The offered name, not the temp one: "x.1.mkv" must not reach the library
	// or hide that "x.mkv" is there already.
	name := dl.Filename
	if name == "" || name == "." || name == ".." || name != filepath.Base(name) {
		name = filepath.Base(src)
	}

	// Pick the destination directory: an explicit per-download target wins;
	// else the library categorizes it when auto-organize is on; otherwise
	// it drops flat into downloads_dir, unmatched.
	destDir := ""
	var matchedCat *library.Category
	if dl.ExpectedFilename != "" {
		// Kept mismatch: leave it unsorted in downloads_dir for inspection,
		// never filed into the library or extracted (matchedCat stays nil).
	} else if dl.TargetDir != "" {
		destDir = dl.TargetDir
	} else if e.library != nil && dl.AutoSubdir {
		libCfg := e.library.Get()
		if libCfg.AutoOrganize {
			if dir, cat, _, ok := library.Resolve(&libCfg, name); ok {
				destDir, matchedCat = dir, cat
			}
		}
	}
	if destDir == "" {
		destDir = e.downloadsDir()
	}
	finalPath, moveNote, waiting := e.moveFinished(downloadID, src, destDir, name, policy, keepWaiting, shown)
	if waiting {
		return
	}

	// Auto-extract flattens the archive's files directly into the resolved
	// folder. Only a matched library category can turn this on — an
	// unmatched file (dropped flat into downloads_dir) is never extracted —
	// and the category's auto_extract is further gated by the download's
	// own opt-out.
	autoExtract := matchedCat != nil && matchedCat.AutoExtract && dl.AutoExtract
	if autoExtract && routing.IsArchive(name) {
		e.bus.Publish(irc.Event{
			Type: irc.EventDownloadStatus,
			Data: map[string]interface{}{
				"download_id": downloadID,
				"status":      "processing",
				"phase":       "extracting",
			},
		})
		extractDir := filepath.Dir(finalPath)

		// Check available disk space before attempting extraction
		var skipExtract bool
		if info, statErr := os.Stat(finalPath); statErr == nil {
			var fsStat syscall.Statfs_t
			if fsErr := syscall.Statfs(extractDir, &fsStat); fsErr == nil {
				available := fsStat.Bavail * uint64(fsStat.Bsize)
				needed := uint64(info.Size())
				if available < needed {
					log.Printf("auto-extract skipped for download %d (%s): insufficient disk space (need %d, have %d)", downloadID, name, needed, available)
					e.bus.Publish(irc.Event{
						Type: irc.EventNotification,
						Data: map[string]string{
							"severity": "warning",
							"message":  fmt.Sprintf("Extraction skipped for %s: insufficient disk space (need %d MB, have %d MB)", name, needed/1024/1024, available/1024/1024),
						},
					})
					skipExtract = true
				}
			}
		}
		if !skipExtract {
			var extracted []string
			var staging string
			var extractErr error
			extracted, staging, extractErr = library.ExtractAny(finalPath, extractDir)
			if extractErr != nil {
				log.Printf("auto-extract failed for download %d (%s): %v", downloadID, name, extractErr)
				e.bus.Publish(irc.Event{
					Type: irc.EventNotification,
					Data: map[string]string{
						"severity": "warning",
						"message":  fmt.Sprintf("Extraction failed for %s: %v", name, extractErr),
					},
				})
				// Archive remains untouched. Download stays completed.
			} else {
				if warning := placeExtracted(finalPath, extractDir, staging, extracted, matchedCat.DeleteArchive); warning != "" {
					e.bus.Publish(irc.Event{
						Type: irc.EventNotification,
						Data: map[string]string{"severity": "warning", "message": warning},
					})
				}
			}
		}
	}

	if moveNote != "" { // before finishTransfer, so the "completed" reload shows it
		if err := e.queue.SetMessage(downloadID, moveNote); err != nil {
			log.Printf("failed to record move note for download %d: %v", downloadID, err)
		}
	}
	e.finishTransfer(downloadID, dl, finalPath, "completed")
}

// moveFinished moves src to destDir/name, or else into downloads_dir. It
// returns where the file is now and a note if that isn't where it should be;
// waiting means the download was parked as "conflict" instead.
//
// placeMu makes "is the name free?" and the move one step for placements
// running side by side.
// ponytail: one lock for all folders, so a long cross-filesystem copy holds up
// the other moves; lock per destination path if that matters.
func (e *Engine) moveFinished(downloadID int64, src, destDir, name, policy string, keepWaiting bool, shown string) (finalPath, moveNote string, waiting bool) {
	// A failed move must not leave the file silently in the hidden temp dir:
	// fall back to the downloads dir and record why on the download.
	e.placeMu.Lock()
	defer e.placeMu.Unlock()
	finalPath = src
	target := filepath.Join(destDir, name)
	// temp_dir may be the destination itself: then there is nothing to move.
	if destDir != "" && !sameFile(src, target) {
		exists := "already exists: " + target
		if policy == "keep_both" || (policy == "overwrite" && (!keepWaiting || shown == exists)) {
			// decided
		} else if _, err := os.Lstat(target); err == nil {
			e.awaitDecision(downloadID, src, exists)
			return "", "", true
		}
		if moved, err := routing.Move(src, destDir, name, policy == "overwrite"); err != nil && moved != "" {
			// The copy worked and only removing the temp file failed: the
			// destination is valid, so don't copy the file a second time.
			log.Printf("download %d: copied to %s but temp file not removed: %v", downloadID, moved, err)
			finalPath = moved
		} else if err != nil {
			log.Printf("routing move failed for download %d: %v", downloadID, err)
			moveNote = fmt.Sprintf("could not move to %s: %v", destDir, fscheck.Describe(err, destDir))
			if fallback := e.downloadsDir(); fallback != "" && filepath.Clean(fallback) != filepath.Clean(destDir) {
				if moved, ferr := routing.Move(src, fallback, name, false); ferr == nil {
					finalPath = moved
					moveNote += "; saved to " + fallback + " instead"
				} else {
					moveNote += fmt.Sprintf("; fallback to %s failed too (%v), file left at %s", fallback, ferr, src)
				}
			} else {
				moveNote += ", file left at " + src
			}
			e.bus.Publish(irc.Event{
				Type: irc.EventNotification,
				Data: map[string]string{
					"severity": "warning",
					"message":  fmt.Sprintf("%s: %s", name, moveNote),
				},
			})
			if keepWaiting && finalPath == src {
				msg := moveNote
				if _, err := os.Lstat(target); err == nil {
					msg = exists
				}
				e.awaitDecision(downloadID, src, msg)
				return "", "", true
			}
		} else {
			finalPath = moved
		}
	}
	return finalPath, moveNote, false
}

// awaitDecision parks a finished download as "conflict": its file stays at src
// until the user resolves or cancels it.
func (e *Engine) awaitDecision(downloadID int64, src, msg string) {
	if err := e.queue.Update(downloadID, func(dl *db.Download) bool {
		if dl.Status == "cancelled" {
			return false
		}
		dl.Status, dl.DestinationPath, dl.ErrorMessage = "conflict", src, msg
		return true
	}); err != nil {
		log.Printf("failed to mark download %d waiting: %v", downloadID, err)
		return
	}
	e.bus.Publish(irc.Event{
		Type: irc.EventDownloadStatus,
		Data: map[string]interface{}{"download_id": downloadID, "status": "conflict", "error": msg},
	})
}

// sameFile reports whether both paths exist and are the same file.
func sameFile(a, b string) bool {
	ai, aerr := os.Stat(a)
	bi, berr := os.Stat(b)
	return aerr == nil && berr == nil && os.SameFile(ai, bi)
}

// finishTransfer marks a download completed at finalPath, records its
// DownloadStat (statStatus is normally "completed", or "stats_only" when the
// temp file was removed instead of routed), and publishes the "completed"
// WebSocket event. The speeds are the ones stored on dl.
func (e *Engine) finishTransfer(downloadID int64, dl *db.Download, finalPath, statStatus string) {
	if err := e.queue.MarkCompleted(downloadID, finalPath, dl.PeakSpeed, dl.AverageSpeed); err != nil {
		log.Printf("failed to mark download %d completed: %v", downloadID, err)
	}

	now := time.Now()
	stat := &db.DownloadStat{
		Filename:    dl.Filename,
		SizeBytes:   dl.Filesize,
		ServerID:    dl.ServerID,
		Channel:     dl.Channel,
		BotNick:     dl.BotNick,
		PackNumber:  dl.PackNumber,
		StartedAt:   dl.StartedAt,
		CompletedAt: &now,
		Status:      statStatus,
		StatsOnly:   dl.StatsOnly,
	}
	if recordErr := e.store.CreateDownloadStat(stat); recordErr != nil {
		log.Printf("warning: could not record download stat: %v", recordErr)
	}

	e.bus.Publish(irc.Event{
		Type: irc.EventDownloadStatus,
		Data: map[string]interface{}{
			"download_id": downloadID,
			"status":      "completed",
			"path":        finalPath,
			"peak_speed":  dl.PeakSpeed,
			"avg_speed":   dl.AverageSpeed,
		},
	})
}

func (e *Engine) downloadsDir() string {
	st, _ := e.runtime()
	return st.DownloadsDir
}

// placeExtracted finishes an extraction: the download is already in its
// resolved category folder, so the extracted files are flattened out of the
// staging directory directly into extractDir, and the archive deleted when
// deleteArchive is set. Flattening never overwrites: a name already taken
// gets a " (n)" suffix. Only the staging directory is cleaned up — never
// other (possibly empty, user-made) folders in extractDir. The archive is
// kept unless every file moved to its own name and nothing is left in
// staging — otherwise the user should look before the original is gone.
// It returns a user-facing warning, or "" when everything went cleanly.
func placeExtracted(archivePath, extractDir, staging string, extracted []string, deleteArchive bool) string {
	var renamed []string
	for _, ef := range extracted {
		dst, err := flattenExtracted(ef, extractDir)
		switch {
		case err != nil:
			log.Printf("flattening extracted file %q: %v", ef, err)
		case filepath.Base(dst) != filepath.Base(ef):
			renamed = append(renamed, filepath.Base(ef)+" → "+filepath.Base(dst))
		}
	}
	var failed []string // anything not moved out: failed moves, symlinks, special files
	filepath.WalkDir(staging, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			failed = append(failed, filepath.Base(path))
		}
		return nil
	})
	if len(failed) == 0 {
		os.RemoveAll(staging)
	}

	name := filepath.Base(archivePath)
	var problems []string
	if len(renamed) > 0 {
		problems = append(problems, "already existed, saved as: "+strings.Join(renamed, ", "))
	}
	if len(failed) > 0 {
		problems = append(problems, "could not be moved (left in hidden folder "+filepath.Base(staging)+"): "+strings.Join(failed, ", "))
	}
	if len(problems) > 0 {
		msg := fmt.Sprintf("Extracted %s with conflicts — %s", name, strings.Join(problems, "; "))
		if deleteArchive {
			msg += ". Archive kept."
		}
		log.Printf("auto-extract: %s", msg)
		return msg
	}
	if deleteArchive {
		log.Printf("auto-extract: deleting archive %q after successful extraction", archivePath)
		if err := os.Remove(archivePath); err != nil {
			log.Printf("auto-extract: failed to remove archive %q: %v", archivePath, err)
		}
	}
	return ""
}

// flattenExtracted moves ef (a file pulled out of an archive, possibly still
// inside a subdirectory the archive created) directly into extractDir, so
// nothing from inside the archive lingers in a subfolder. It never replaces
// an existing entry: "name.ext" becomes "name (1).ext", "name (2).ext", …
// It returns where the file ended up.
func flattenExtracted(ef, extractDir string) (string, error) {
	if filepath.Dir(ef) == extractDir {
		return ef, nil
	}
	base := filepath.Base(ef)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	dst := filepath.Join(extractDir, base)
	for n := 1; ; n++ {
		// ponytail: Lstat-then-Rename is racy against another writer in the
		// same folder; renameat2(RENAME_NOREPLACE) if that ever matters.
		if _, err := os.Lstat(dst); os.IsNotExist(err) {
			break
		} else if err != nil {
			return "", err
		}
		dst = filepath.Join(extractDir, fmt.Sprintf("%s (%d)%s", stem, n, ext))
	}
	if err := os.Rename(ef, dst); err != nil {
		return "", err
	}
	return dst, nil
}

// humanSizePtr formats a byte count as a short human-readable size string
// (matching the "1.4G" style bots use in advertisements).
func humanSizePtr(bytes int64) *string {
	units := []string{"B", "K", "M", "G", "T"}
	v := float64(bytes)
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	s := fmt.Sprintf("%.1f%s", v, units[i])
	return &s
}

func (e *Engine) checkBotHintMessage(serverID int64, botNick, message string) {
	msgLower := strings.ToLower(message)

	// The bot says the requested pack doesn't exist — the index entry that led
	// here is stale. Fail the download and evict the bot+pack from the index.
	for _, hint := range []string{"invalid pack", "no such pack", "pack does not exist"} {
		if !strings.Contains(msgLower, hint) {
			continue
		}
		e.mu.Lock()
		key := pendingKey(serverID, botNick)
		pending := e.pendingByBot[key]
		if pending != nil {
			delete(e.pendingByBot, key)
		}
		e.mu.Unlock()
		if pending == nil {
			return
		}
		e.failDownload(pending.DownloadID, fmt.Sprintf("Bot %s: %s", botNick, message))
		if dl, err := e.store.GetDownload(pending.DownloadID); err == nil && dl.PackNumber > 0 {
			if err := e.store.EvictStaleIndexedFiles(dl.ServerID, botNick, dl.PackNumber, ""); err != nil {
				log.Printf("failed to evict stale index entry for %s pack %d: %v", botNick, dl.PackNumber, err)
			}
		}
		e.bus.Publish(irc.Event{
			Type:     irc.EventNotification,
			ServerID: serverID,
			Data: map[string]string{
				"severity": "warning",
				"message":  fmt.Sprintf("Bot %s says: %s — removed stale index entry", botNick, message),
			},
		})
		return
	}

	hints := []string{"passive", "firewall", "can't connect", "dcc rejected", "unable to connect"}
	for _, hint := range hints {
		if strings.Contains(msgLower, hint) {
			// Consume the pending slot — needs_action is terminal until the
			// user intervenes, so don't leave it to the expiry sweeper.
			e.mu.Lock()
			key := pendingKey(serverID, botNick)
			pending := e.pendingByBot[key]
			if pending != nil {
				delete(e.pendingByBot, key)
			}
			e.mu.Unlock()
			if pending != nil {
				e.queue.MarkNeedsAction(pending.DownloadID,
					fmt.Sprintf("Bot message: %s", message))
				e.bus.Publish(irc.Event{
					Type:     irc.EventNotification,
					ServerID: serverID,
					Data: map[string]string{
						"severity": "action",
						"message":  fmt.Sprintf("Bot %s says: %s", botNick, message),
					},
				})
			}
			break
		}
	}
}

// sameFilename compares names the way bots mangle them: case and the
// space/underscore swap some bots apply to filenames in DCC SEND.
func sameFilename(a, b string) bool {
	norm := func(s string) string { return strings.ReplaceAll(s, " ", "_") }
	return strings.EqualFold(norm(a), norm(b))
}

// downloadForOffer finds another download from the same bot that expects
// filename and is not finished or running.
// ponytail: scans all downloads; add a filtered query if the table gets big.
func (e *Engine) downloadForOffer(dl *db.Download, filename string) (*db.Download, error) {
	all, err := e.store.GetDownloads("")
	if err != nil {
		return nil, err
	}
	for i := range all {
		o := &all[i]
		if o.ID == dl.ID || o.ServerID != dl.ServerID || !strings.EqualFold(o.BotNick, dl.BotNick) || !sameFilename(o.Filename, filename) {
			continue
		}
		switch o.Status {
		case "queued", "failed", "cancelled":
			return o, nil
		}
	}
	return nil, nil
}
