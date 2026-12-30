package harness

import (
	"context"
	"sync"
	"time"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/storesync"
)

// The store gets the sealed session summary, and a backup when anything changed, every
// store.every (Settings › Remotes; an hour unless set). Only the main harness of a project sends,
// and only with a secret, so nothing goes in the clear on a schedule.

var sendMu sync.Mutex // one send at a time: the schedule and Send now share it

// sendDue reports whether a send last made at last (RFC 3339, or empty for never) is due.
func sendDue(now time.Time, last string, every time.Duration) bool {
	if every <= 0 {
		return false
	}
	t, err := time.Parse(time.RFC3339, last)
	return err != nil || now.Sub(t) >= every
}

// sendToStore sends the sealed summary, then a backup if anything changed, and returns what happened.
func (rt *Runtime) sendToStore(ctx context.Context) map[string]any {
	sendMu.Lock()
	defer sendMu.Unlock()
	out := map[string]any{}
	st, err := storesync.SendSealed(ctx, rt.root, rt.cfg)
	out["sessions"], out["seq"] = st.Sessions, st.Seq
	if err != nil {
		out["sessionsError"] = err.Error()
	}
	b, _, err := rt.backup(ctx, true)
	if err != nil {
		out["backupError"] = err.Error()
	} else {
		out["backup"] = b
	}
	rt.log.Append(events.Event{Ev: "remote-send", Data: map[string]any{"sessions": st.Sessions, "ok": out["sessionsError"] == nil && out["backupError"] == nil}})
	return out
}

func (rt *Runtime) startSchedule() {
	if rt.session {
		return
	}
	rt.schedStop = make(chan struct{})
	go func() {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-rt.schedStop:
				return
			case now := <-tick.C:
				s := rt.cfg.Store
				if s == nil || !storesync.SendsSealed() {
					continue
				}
				every, err := config.SendEvery(s.Every)
				if err != nil || !sendDue(now, storesync.ReadSealedState(rt.root).At, every) {
					continue
				}
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
				rt.sendToStore(ctx)
				cancel()
			}
		}
	}()
}
