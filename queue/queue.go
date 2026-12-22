package queue

import (
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/RealDtx/maxwell-irc/db"
)

type Queue struct {
	mu    sync.Mutex // guards every read-modify-write, see Update
	store db.Store
}

func New(store db.Store) *Queue {
	return &Queue{store: store}
}

func (q *Queue) Add(serverID int64, channel, botNick string, packNumber int, filename string, filesize int64, statsOnly bool, autoExtract bool, autoSubdir bool) (*db.Download, error) {
	dl := &db.Download{
		ServerID:    serverID,
		Channel:     channel,
		BotNick:     botNick,
		PackNumber:  packNumber,
		Filename:    filename,
		Filesize:    filesize,
		Status:      "queued",
		StatsOnly:   statsOnly,
		AutoExtract: autoExtract,
		AutoSubdir:  autoSubdir,
	}

	if err := q.store.CreateDownload(dl); err != nil {
		return nil, fmt.Errorf("creating download: %w", err)
	}

	return dl, nil
}

// ErrStatus is returned when a download's current status doesn't allow the
// requested change (e.g. retrying a running download).
var ErrStatus = errors.New("not possible in the download's current status")

// Update is the only way to change an existing download row: read, change and
// write happen under one lock, so a progress flush can't write back a row it
// read before the user cancelled. fn returns false to refuse the change.
// ponytail: one lock for all downloads; targeted UPDATEs if it ever contends.
func (q *Queue) Update(id int64, fn func(dl *db.Download) bool) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	dl, err := q.store.GetDownload(id)
	if err != nil {
		return err
	}
	if !fn(dl) {
		return fmt.Errorf("download %d is %s: %w", id, dl.Status, ErrStatus)
	}
	return q.store.UpdateDownload(dl)
}

// MarkProcessing marks a download as having finished its DCC transfer and
// entered post-processing (moving/hooks/extraction). It is not counted as
// "downloading" by the dispatcher, so the freed slot can be reused
// immediately while post-processing continues in the background. A download
// the user cancelled is refused.
func (q *Queue) MarkProcessing(id int64, destPath string) error {
	return q.Update(id, func(dl *db.Download) bool {
		if dl.Status == "cancelled" {
			return false
		}
		dl.Status = "processing"
		dl.DestinationPath = destPath
		dl.DownloadedBytes = dl.Filesize
		return true
	})
}

func (q *Queue) MarkCompleted(id int64, destPath string, peakSpeed, avgSpeed int64) error {
	return q.Update(id, func(dl *db.Download) bool {
		now := time.Now()
		dl.Status = "completed"
		dl.CompletedAt = &now
		dl.DestinationPath = destPath
		dl.DownloadedBytes = dl.Filesize
		dl.PeakSpeed = peakSpeed
		dl.AverageSpeed = avgSpeed
		return true
	})
}

// MarkFailed records a failure; a download the user cancelled stays cancelled.
func (q *Queue) MarkFailed(id int64, errMsg string) error {
	return q.Update(id, func(dl *db.Download) bool {
		if dl.Status == "cancelled" {
			return false
		}
		dl.Status = "failed"
		dl.ErrorMessage = errMsg
		return true
	})
}

// SetMessage records a note on a download without changing its status,
// e.g. a completed download whose file could not be moved where intended.
func (q *Queue) SetMessage(id int64, msg string) error {
	return q.Update(id, func(dl *db.Download) bool { dl.ErrorMessage = msg; return true })
}

func (q *Queue) MarkNeedsAction(id int64, msg string) error {
	return q.Update(id, func(dl *db.Download) bool {
		if dl.Status == "cancelled" {
			return false
		}
		dl.Status = "needs_action"
		dl.ErrorMessage = msg
		return true
	})
}

func (q *Queue) Cancel(id int64) error {
	_, _, err := q.cancel(id)
	return err
}

// cancel is Cancel, also reporting the status the download had before and the
// path it claimed: its partial file or, for one that was waiting on a
// conflict, the finished file. Either is to be discarded.
func (q *Queue) cancel(id int64) (was, path string, err error) {
	err = q.Update(id, func(dl *db.Download) bool {
		was = dl.Status
		switch was {
		case "completed", "processing": // the file is already here
			return false
		case "conflict":
			dl.ErrorMessage = ""
		}
		path, dl.DestinationPath = dl.DestinationPath, ""
		dl.Status = "cancelled"
		return true
	})
	return was, path, err
}

func (q *Queue) Retry(id int64) error {
	return q.Update(id, func(dl *db.Download) bool {
		switch dl.Status {
		case "failed", "cancelled", "needs_action":
		default:
			return false
		}
		dl.Status = "queued"
		dl.ErrorMessage = ""
		if dl.ExpectedFilename != "" { // re-check the offer against what we wanted
			dl.Filename, dl.ExpectedFilename = dl.ExpectedFilename, ""
		}
		dl.DownloadedBytes = 0
		dl.SSL = false
		dl.StartedAt = nil
		dl.CompletedAt = nil
		return true
	})
}

func (q *Queue) MoveToFront(id int64) error {
	floor := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

	queued, err := q.store.GetDownloads("queued")
	if err != nil {
		return err
	}

	// Find the minimum created_at among other queued items
	minTime := time.Now()
	hasOthers := false
	for _, item := range queued {
		if item.ID != id {
			if !hasOthers || item.CreatedAt.Before(minTime) {
				minTime = item.CreatedAt
				hasOthers = true
			}
		}
	}

	var target time.Time
	if !hasOthers {
		target = floor
	} else {
		candidate := minTime.Add(-time.Second)
		if candidate.Before(floor) {
			// Note: if multiple items are promoted and both reach the floor,
			// their ordering becomes non-deterministic. In practice this requires
			// as many MoveToFront calls as there are seconds since year 2000.
			target = floor
		} else {
			target = candidate
		}
	}

	return q.Update(id, func(dl *db.Download) bool { dl.CreatedAt = target; return true })
}

func (q *Queue) UpdateDestinationPath(id int64, path string) error {
	return q.Update(id, func(dl *db.Download) bool { dl.DestinationPath = path; return true })
}

func (q *Queue) UpdateProgress(id int64, bytesReceived, peakSpeed, avgSpeed int64) error {
	return q.Update(id, func(dl *db.Download) bool {
		dl.DownloadedBytes = bytesReceived
		dl.PeakSpeed = peakSpeed
		dl.AverageSpeed = avgSpeed
		return true
	})
}

// RequeueInterrupted recovers from an unclean shutdown, at startup.
// "downloading" rows are queued again, keeping the path of their .part to
// resume from; one whose file is already complete counts as "processing".
// A "processing" row whose file is still at its temporary path wasn't moved
// yet: it stays as it is, for the engine to place. Any other "processing" row
// is completed: the file was moved, only the rest of the post-processing was
// interrupted.
func (q *Queue) RequeueInterrupted() error {
	downloads, err := q.store.GetDownloads("downloading")
	if err != nil {
		return err
	}
	for _, dl := range downloads {
		// A crash right after the last byte: the .part has its final name.
		if info, err := os.Lstat(dl.DestinationPath); err == nil && info.Mode().IsRegular() && info.Size() == dl.Filesize {
			dl.Status = "processing"
		} else {
			dl.Status, dl.StartedAt = "queued", nil
		}
		if err := q.store.UpdateDownload(&dl); err != nil {
			return err
		}
	}

	processing, err := q.store.GetDownloads("processing")
	if err != nil {
		return err
	}
	for _, dl := range processing {
		if info, err := os.Lstat(dl.DestinationPath); err == nil && info.Mode().IsRegular() {
			continue
		}
		log.Printf("download %d was interrupted mid-processing; marking completed at %s", dl.ID, dl.DestinationPath)
		now := time.Now()
		dl.Status = "completed"
		dl.CompletedAt = &now
		if err := q.store.UpdateDownload(&dl); err != nil {
			return err
		}
	}
	return nil
}
