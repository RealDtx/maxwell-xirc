package main

import (
	"os"
	"time"
)

// engineGrace is how long IRC waits for the engine to stop. It is below the
// 10 s limit on exit, so the QUIT still goes out while the engine is busy.
const engineGrace = 8 * time.Second

// stopEngineThenIRC stops the engine before IRC: an offer being answered must
// not find the connection gone and fail its download. If the engine takes
// longer than grace (a move or an extraction), IRC is shut down meanwhile.
// Returns once the engine has stopped.
func stopEngineThenIRC(engine interface{ Stop() }, irc interface{ Shutdown() }, grace time.Duration) {
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		engine.Stop()
	}()
	select {
	case <-stopped:
	case <-time.After(grace):
	}
	irc.Shutdown()
	<-stopped
}

// ensureLogDir creates the log directory, or takes group write and all access
// for others away from an existing one: channel logs are private.
func ensureLogDir(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm()&0o027 == 0 {
		return err
	}
	return os.Chmod(dir, info.Mode()&^0o027)
}
