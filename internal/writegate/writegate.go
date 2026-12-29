// Package writegate sends every Modbus write a flow makes through HotLoop's write gate (driverkit/gate), the same gate Gateway's own writes pass
// through: the master switch, the tag's writable flag and range, then an audit row opened before the value reaches the wire and completed after,
// and a refusal recorded as a refusal.
//
// Flow keeps its own tag and audit tables in its state database. A write target is armed the first time a flow writes to it, so a flow that wrote
// yesterday writes today; what changes is that every write is now on record, and an operator can set a range on a target or switch it off.
package writegate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HotLoop-io/hotloop/driverkit"
	"github.com/HotLoop-io/hotloop/driverkit/gate"
)

// Source is the door every flow write comes through, as the audit row names it.
const Source = "flow"

// Writer is the write gate over Flow's own state database.
type Writer struct {
	db      *sql.DB
	enabled atomic.Bool
	log     *slog.Logger
	mu      sync.Mutex
}

// Open creates the tag and audit tables if they are not there and returns the writer. enabled is the master switch.
func Open(db *sql.DB, enabled bool, log *slog.Logger) (*Writer, error) {
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS write_tag (
			device    TEXT NOT NULL,
			tag       TEXT NOT NULL,
			writable  INTEGER NOT NULL DEFAULT 1,
			has_range INTEGER NOT NULL DEFAULT 0,
			min_value REAL NOT NULL DEFAULT 0,
			max_value REAL NOT NULL DEFAULT 0,
			armed_at  TEXT NOT NULL,
			PRIMARY KEY (device, tag)
		) WITHOUT ROWID`,
		`CREATE TABLE IF NOT EXISTS write_audit (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			at         TEXT NOT NULL,
			device     TEXT NOT NULL,
			tag        TEXT NOT NULL,
			value      TEXT NOT NULL,
			prior      TEXT NOT NULL DEFAULT '',
			actor      TEXT NOT NULL,
			source     TEXT NOT NULL,
			succeeded  INTEGER,
			error      TEXT NOT NULL DEFAULT '',
			latency_ms INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS write_audit_tag ON write_audit (device, tag, id)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			return nil, fmt.Errorf("creating the write gate tables: %w", err)
		}
	}
	if log == nil {
		log = slog.Default()
	}
	w := &Writer{db: db, log: log}
	w.enabled.Store(enabled)
	return w, nil
}

// SetEnabled flips the master switch; the next write sees it.
func (w *Writer) SetEnabled(on bool) { w.enabled.Store(on) }

// Request is one write a flow node makes: one Modbus write request, whatever number of registers it carries.
type Request struct {
	// Device names the equipment, host:port and unit. Tag names the target on it, area and address, such as holding:100:float32.
	Device, Tag string
	// Actor is the flow and node that asked.
	Actor string
	// Display is the value as the audit row shows it: a number, or the list for a block.
	Display string
	// Number is set when the request carries exactly one number, so the tag's range applies to it.
	Number *float64
}

// Do puts the request through the gate and, if the gate lets it through, runs send, which makes the write on the wire. The error it returns
// matches gate.ErrNotSent when the write never reached the device, and gate.ErrDeviceFailed when it came back from the device.
func (w *Writer) Do(ctx context.Context, r Request, send func(context.Context) error) error {
	// A single number is a number, so the tag's range applies to it. A block carries a list, which the gate shows as text, and a range is for one
	// number, so it does not apply to a list.
	val := driverkit.StringValue(r.Display)
	if r.Number != nil {
		val = driverkit.FloatValue(*r.Number)
	}
	g := gate.New(gate.Deps{
		Policy: func() gate.Policy {
			on := w.enabled.Load()
			return gate.Policy{AllowWrites: on, AllowMCPWrites: on, ConfirmWrites: false}
		},
		Tags:   tagTable{w},
		Audit:  auditTable{w},
		Device: func(string) gate.Device { return oneShot{send} },
		Prior:  w.prior,
		Event: func(ctx context.Context, l gate.Level, _ bool, subject, actor, msg string) {
			switch l {
			case gate.Error:
				w.log.Error("write", "tag", subject, "actor", actor, "detail", msg)
			case gate.Warning:
				w.log.Warn("write", "tag", subject, "actor", actor, "detail", msg)
			default:
				w.log.Info("write", "tag", subject, "actor", actor, "detail", msg)
			}
		},
		Log: w.log,
	})
	req := gate.Request{Key: gate.TagKey{DeviceID: r.Device, TagName: r.Tag}, Value: val, Actor: r.Actor, Source: Source}
	return g.Write(ctx, req)
}

// Refused reports whether err says the write never reached the device.
func Refused(err error) bool { return errors.Is(err, gate.ErrNotSent) }

// prior is the last value written to a target, as text.
func (w *Writer) prior(k gate.TagKey) (string, bool) {
	var v string
	err := w.db.QueryRow(`SELECT value FROM write_audit WHERE device = ? AND tag = ? AND succeeded = 1 ORDER BY id DESC LIMIT 1`, k.DeviceID, k.TagName).Scan(&v)
	return v, err == nil
}

// tagTable is Flow's tags as the gate looks them up: a target a flow writes to is armed the first time it is seen.
type tagTable struct{ w *Writer }

func (t tagTable) Tag(ctx context.Context, k gate.TagKey) (gate.Tag, error) {
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	if _, err := t.w.db.ExecContext(ctx, `INSERT OR IGNORE INTO write_tag (device, tag, armed_at) VALUES (?, ?, ?)`,
		k.DeviceID, k.TagName, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return gate.Tag{}, err
	}
	var writable, hasRange int
	tag := gate.Tag{DeviceID: k.DeviceID, Name: k.TagName}
	err := t.w.db.QueryRowContext(ctx, `SELECT writable, has_range, min_value, max_value FROM write_tag WHERE device = ? AND tag = ?`,
		k.DeviceID, k.TagName).Scan(&writable, &hasRange, &tag.MinValue, &tag.MaxValue)
	tag.Writable, tag.HasRange = writable != 0, hasRange != 0
	return tag, err
}

// auditTable is the write audit trail in Flow's database.
type auditTable struct{ w *Writer }

func (a auditTable) BeginWriteAudit(ctx context.Context, r gate.WriteAudit) (int64, error) {
	res, err := a.w.db.ExecContext(ctx, `INSERT INTO write_audit (at, device, tag, value, prior, actor, source) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		time.Now().UTC().Format(time.RFC3339Nano), r.DeviceID, r.TagName, r.Value, r.Prior, r.Actor, r.Source)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (a auditTable) FinishWriteAudit(ctx context.Context, id int64, ok bool, errMsg string, latency time.Duration) error {
	s := 0
	if ok {
		s = 1
	}
	_, err := a.w.db.ExecContext(ctx, `UPDATE write_audit SET succeeded = ?, error = ?, latency_ms = ? WHERE id = ?`, s, errMsg, latency.Milliseconds(), id)
	return err
}

// oneShot is the device of one write: the send function the node handed in.
type oneShot struct {
	send func(context.Context) error
}

func (oneShot) CommandReady(gate.Tag, gate.Value) error                     { return nil }
func (o oneShot) Write(ctx context.Context, _ gate.Tag, _ gate.Value) error { return o.send(ctx) }
func (oneShot) ReadBack(context.Context, gate.Tag)                          {}
func (oneShot) Connected() bool                                             { return true }
