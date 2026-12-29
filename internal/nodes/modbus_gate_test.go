package nodes

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HotLoop-io/hotloop-flow/internal/store"
	"github.com/HotLoop-io/hotloop-flow/internal/writegate"
	"github.com/HotLoop-io/hotloop/driverkit/gate"
)

func gateRig(t *testing.T, enabled bool) (*sql.DB, *writegate.Writer) {
	t.Helper()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "state.db"), store.SQLiteOptions{Synchronous: "normal"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	w, err := writegate.Open(st.DB(), enabled, nil)
	if err != nil {
		t.Fatal(err)
	}
	SetWriteGate(w)
	t.Cleanup(func() { SetWriteGate(nil) })
	return st.DB(), w
}

type auditRow struct {
	value, actor, source, errText, tag, device string
	ok                                         sql.NullInt64
}

func auditRows(t *testing.T, db *sql.DB) []auditRow {
	t.Helper()
	rows, err := db.Query(`SELECT device, tag, value, actor, source, succeeded, error FROM write_audit ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []auditRow
	for rows.Next() {
		var r auditRow
		if err := rows.Scan(&r.device, &r.tag, &r.value, &r.actor, &r.source, &r.ok, &r.errText); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func TestAWriteIsOnRecordAndArmsItsTargetTheFirstTime(t *testing.T) {
	slave, c := startParity(t)
	db, _ := gateRig(t, true)
	if err := c.WriteRegisters(100, []uint16{7, 9}); err != nil {
		t.Fatal(err)
	}
	slave.mu.Lock()
	got := [2]uint16{slave.holding[100], slave.holding[101]}
	slave.mu.Unlock()
	if got != [2]uint16{7, 9} {
		t.Fatalf("the write did not reach the device: %v", got)
	}
	rows := auditRows(t, db)
	if len(rows) != 1 || rows[0].device != "sim/unit1" || rows[0].tag != "holding:100:uint16" || rows[0].value != "[7 9]" ||
		rows[0].actor != "flow:test/node" || rows[0].source != "flow" || rows[0].ok.Int64 != 1 {
		t.Fatalf("audit %+v", rows)
	}
	var armed int
	db.QueryRow(`SELECT COUNT(*) FROM write_tag WHERE writable = 1`).Scan(&armed)
	if armed != 1 {
		t.Fatalf("the target was not armed on its first write: %d", armed)
	}
}

func TestTheMasterSwitchOffRefusesAndRecordsTheRefusal(t *testing.T) {
	slave, c := startParity(t)
	db, w := gateRig(t, false)
	err := c.WriteRegister(100, 5)
	if !errors.Is(err, gate.ErrNotSent) || !errors.Is(err, gate.ErrWritesDisabled) {
		t.Fatalf("want a refusal, got %v", err)
	}
	slave.mu.Lock()
	_, wrote := slave.holding[100]
	slave.mu.Unlock()
	if wrote {
		t.Fatal("a refused write reached the device")
	}
	rows := auditRows(t, db)
	if len(rows) != 1 || rows[0].ok.Int64 != 0 || !strings.HasPrefix(rows[0].errText, "refused:") {
		t.Fatalf("a refusal must be recorded as one: %+v", rows)
	}
	w.SetEnabled(true)
	if err := c.WriteRegister(100, 5); err != nil {
		t.Fatalf("switched on, the write goes: %v", err)
	}
}

func TestATargetsRangeAndItsOffSwitchAreHonoured(t *testing.T) {
	slave, c := startParity(t)
	db, _ := gateRig(t, true)
	if err := c.WriteRegister(100, 5); err != nil { // arms holding:100:uint16
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE write_tag SET has_range = 1, min_value = 0, max_value = 400`); err != nil {
		t.Fatal(err)
	}
	if err := c.WriteRegister(100, 500); !errors.Is(err, gate.ErrOutOfRange) {
		t.Fatalf("out of range must be refused: %v", err)
	}
	slave.mu.Lock()
	v := slave.holding[100]
	slave.mu.Unlock()
	if v != 5 {
		t.Fatalf("the refused value reached the device: %d", v)
	}
	if _, err := db.Exec(`UPDATE write_tag SET writable = 0`); err != nil {
		t.Fatal(err)
	}
	if err := c.WriteRegister(100, 6); !errors.Is(err, gate.ErrTagNotWritable) {
		t.Fatalf("a switched-off target must be refused: %v", err)
	}
	if n := len(auditRows(t, db)); n != 3 {
		t.Fatalf("every attempt is on record, got %d rows", n)
	}
}

func TestADeviceErrorIsRecordedAsTheDevicesOwn(t *testing.T) {
	_, c := startParity(t)
	db, _ := gateRig(t, true)
	c.s.Close()
	err := c.WriteRegister(100, 1)
	if err == nil || errors.Is(err, gate.ErrNotSent) {
		t.Fatalf("a write that reached for the wire and failed is the device's: %v", err)
	}
	if rows := auditRows(t, db); len(rows) != 1 || rows[0].ok.Int64 != 0 || rows[0].errText == "" {
		t.Fatalf("%+v", rows)
	}
}
