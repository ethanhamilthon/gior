package giorlib

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"syscall"
)

// Keep row keys for updates; history sequences are shared across sessions.
func turnHistory(ctx context.Context, tx *sql.Tx, id string) ([]Record, error) {
	rows, err := tx.QueryContext(ctx, "SELECT seq,data FROM history WHERE session=? ORDER BY seq", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hist []Record
	for rows.Next() {
		var rec Record
		var data []byte
		if err := rows.Scan(&rec.seq, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &rec); err != nil {
			return nil, err
		}
		hist = append(hist, rec)
	}
	return hist, rows.Err()
}

type target struct{ record, image int } // image == -1 for tool outputs

// Reserve existing IDs before backfilling legacy rows on the first commit.
func (t *Turn) indexRecords(records []Record, start int) {
	var missing []target
	add := func(id string, x target) {
		if id == "" {
			missing = append(missing, x)
		} else {
			t.ids[id] = x
		}
	}
	for n, r := range records {
		if r.Role == "tool" {
			add(r.ID, target{start + n, -1})
		}
		for j, img := range r.Images {
			add(img.ID, target{start + n, j})
		}
	}
	for _, x := range missing {
		id := newID()[:10]
		for {
			if _, ok := t.ids[id]; !ok {
				break
			}
			id = newID()[:10]
		}
		t.ids[id] = x
		r := &records[x.record-start]
		if x.image < 0 {
			r.ID = id
		} else {
			r.Images[x.image].ID = id
		}
		if r.seq != 0 {
			t.dirty[x.record] = true
		}
	}
}

// Stage changes with the calling tool's result. Publish only after commit.
func (t *Turn) changeContext(name string, args []any) error {
	var targets []target
	switch name {
	case "drop_images":
		var keep int64
		if len(args) > 0 {
			opts := obj(args[0])
			n, ok := opts["keep"].(int64)
			if len(args) != 1 || len(opts) != 1 || !ok || n < 0 {
				return fmt.Errorf("expected drop_images() or drop_images({keep=N}) with a non-negative integer")
			}
			keep = n
		}
		for i := len(t.history) - 1; i >= 0; i-- {
			imgs := t.history[i].Images
			for j := len(imgs) - 1; j >= 0; j-- {
				if imgs[j].Dropped {
					continue
				}
				if keep > 0 {
					keep--
					continue
				}
				targets = append(targets, target{i, j})
			}
		}
		name = "drop"
	case "drop", "recover":
		if len(args) == 0 {
			return fmt.Errorf("%s requires at least one ID", name)
		}
		for _, arg := range args {
			id := str(arg)
			x, ok := t.ids[id]
			if !ok || (name == "drop" && x.image >= 0) {
				return fmt.Errorf("invalid %s ID %q", name, id)
			}
			targets = append(targets, x)
		}
	default:
		return fmt.Errorf("unknown context operation")
	}
	var change ContextChange
	for _, x := range targets {
		r := &t.history[x.record]
		flag, count := &r.Dropped, &change.Outputs
		if x.image >= 0 {
			flag, count = &r.Images[x.image].Dropped, &change.Images
		}
		drop := name == "drop"
		if *flag == drop {
			continue
		}
		*flag = drop
		*count++
		t.dirty[x.record] = true
	}
	if change.Outputs+change.Images > 0 {
		t.changes = append(t.changes, Event{Kind: name, Change: &change, SessionID: t.id, TurnID: t.turn})
	}
	return nil
}

// Drop hides tool outputs of an idle session from future requests. Data stays recoverable.
func (r *Runtime) Drop(ctx context.Context, sessionID string, ids ...string) (ContextChange, error) {
	args := make([]any, len(ids))
	for n, id := range ids {
		args[n] = id
	}
	return r.changeSession(ctx, sessionID, "drop", args)
}

// DropImages hides all but the latest keep images of an idle session.
func (r *Runtime) DropImages(ctx context.Context, sessionID string, keep int) (ContextChange, error) {
	if keep < 0 {
		return ContextChange{}, fmt.Errorf("keep must be non-negative")
	}
	return r.changeSession(ctx, sessionID, "drop_images", []any{object{"keep": int64(keep)}})
}

// Hold the runtime lock like Turn so no turn can start between the checks and the write.
func (r *Runtime) changeSession(ctx context.Context, id, op string, args []any) (ContextChange, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return ContextChange{}, ErrClosed
	}
	if r.active[id] != nil {
		return ContextChange{}, ErrBusy
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return ContextChange{}, err
	}
	defer tx.Rollback()
	if _, draft := r.drafts[id]; !draft {
		if _, err = lookup(tx, id); err != nil {
			return ContextChange{}, fmt.Errorf("session %q: %w", id, err)
		}
	}
	var pid int
	err = tx.QueryRow("SELECT pid FROM locks WHERE session=?", id).Scan(&pid)
	if err == nil {
		if syscall.Kill(pid, 0) != syscall.ESRCH {
			return ContextChange{}, ErrBusy
		}
	} else if err != sql.ErrNoRows {
		return ContextChange{}, err
	}
	hist, err := turnHistory(ctx, tx, id)
	if err != nil {
		return ContextChange{}, err
	}
	t := &Turn{id: id, history: hist, ids: map[string]target{}, dirty: map[int]bool{}}
	t.indexRecords(hist, 0)
	if err = t.changeContext(op, args); err != nil {
		return ContextChange{}, err
	}
	for n := range t.dirty {
		rec := t.history[n]
		if _, err = tx.Exec("UPDATE history SET data=? WHERE session=? AND seq=?", encoded(rec), id, rec.seq); err != nil {
			return ContextChange{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return ContextChange{}, err
	}
	var change ContextChange
	for _, ev := range t.changes {
		change = *ev.Change
	}
	return change, nil
}
