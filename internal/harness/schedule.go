package harness

import (
	"context"
	"sync"
	"time"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/storesync"
)

// The store gets the sealed session summary, and a backup when anything changed, and a planner gets
// the sealed summary, every store.every (Settings › Remotes; an hour unless set). Only the main
// harness of a project sends, and only with a secret, so nothing goes in the clear on a schedule.

var sendMu sync.Mutex // one send at a time: the schedule and Send now share it

// sendDue reports whether a send last made at last (RFC 3339, or empty for never) is due.
func sendDue(now time.Time, last string, every time.Duration) bool {
	if every <= 0 {
		return false
	}
	t, err := time.Parse(time.RFC3339, last)
	return err != nil || now.Sub(t) >= every
}

// sendToStore sends to each remote that is set: the store gets the sealed summary, then a backup if
// anything changed; a planner gets the sealed summary. It returns what happened.
func (rt *Runtime) sendToStore(ctx context.Context) map[string]any {
	sendMu.Lock()
	defer sendMu.Unlock()
	out := map[string]any{}
	ok := true
	if rt.cfg.Store != nil {
		st, err := storesync.SendSealed(ctx, rt.root, rt.cfg)
		out["sessions"], out["seq"] = st.Sessions, st.Seq
		if err != nil {
			out["sessionsError"], ok = err.Error(), false
		}
		b, _, err := rt.backup(ctx, true)
		if err != nil {
			out["backupError"], ok = err.Error(), false
		} else {
			out["backup"] = b
		}
	}
	if rt.cfg.Planner != nil {
		p, err := storesync.SyncPlanner(ctx, rt.root, rt.cfg)
		out["planner"] = p.Sent
		if err != nil {
			out["plannerError"], ok = err.Error(), false
		}
	}
	rt.log.Append(events.Event{Ev: "remote-send", Data: map[string]any{"ok": ok}})
	return out
}

// lastSend is when the schedule last sent: the store's send, or the planner's when there is no store.
func (rt *Runtime) lastSend() string {
	if rt.cfg.Store != nil {
		return storesync.ReadSealedState(rt.root).At
	}
	return storesync.ReadPlannerState(rt.root).At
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
				if (rt.cfg.Store == nil && rt.cfg.Planner == nil) || !storesync.SendsSealed() {
					continue
				}
				every := config.DefaultEvery
				if s := rt.cfg.Store; s != nil {
					var err error
					if every, err = config.SendEvery(s.Every); err != nil {
						continue
					}
				}
				if !sendDue(now, rt.lastSend(), every) {
					continue
				}
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
				rt.sendToStore(ctx)
				cancel()
			}
		}
	}()
}
