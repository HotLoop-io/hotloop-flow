package nodes

import (
	"errors"
	"strings"
	"testing"

	"github.com/HotLoop-io/hotloop/driverkit/gate"
)

// Every S7 write goes through the write gate: a number, a bit and a string. The
// CPU is the snap7 server the other S7 tests use, so a write that was refused is
// proved by reading the value back from the server and finding it unchanged.

func s7Read1(t *testing.T, svc *credServices, cfg string) any {
	t.Helper()
	got, _, err := s7ReadOnce(t, svc, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestAnS7WriteIsOnRecordAndArmsItsTargetTheFirstTime(t *testing.T) {
	addr := requireEnv(t, "HOTLOOP_FLOW_TEST_S7")
	svc, done := s7Live(t, addr, "")
	defer done()
	db, _ := gateRig(t, true)

	if err := s7WriteOnce(t, svc, `"address":"DB2.DBW50","dataType":"int16"`, `{"payload":321}`); err != nil {
		t.Fatal(err)
	}
	if got := s7Read1(t, svc, `"address":"DB2.DBW50","dataType":"int16"`); got != 321.0 {
		t.Fatalf("the write did not reach the CPU: %v", got)
	}
	rows := auditRows(t, db)
	if len(rows) != 1 || rows[0].tag != "DB2.DBW50" || rows[0].value != "321" || rows[0].source != "flow" ||
		rows[0].ok.Int64 != 1 || !strings.HasPrefix(rows[0].actor, "flow:") || !strings.HasSuffix(rows[0].device, "/rack0/slot1") {
		t.Fatalf("audit %+v", rows)
	}
	var armed int
	db.QueryRow(`SELECT COUNT(*) FROM write_tag WHERE writable = 1`).Scan(&armed)
	if armed != 1 {
		t.Fatalf("the target was not armed on its first write: %d", armed)
	}
}

func TestTheMasterSwitchOffKeepsEveryKindOfS7WriteFromTheCPU(t *testing.T) {
	addr := requireEnv(t, "HOTLOOP_FLOW_TEST_S7")
	svc, done := s7Live(t, addr, "")
	defer done()
	db, w := gateRig(t, true)

	// The simulator's DB2 starts as zeros, so the STRING at DBB40 has no room until its maximum length byte is set. The test that sets it in s7_test.go may not have run first.
	if err := s7WriteOnce(t, svc, `"address":"DB2.DBB40","dataType":"uint8"`, `{"payload":10}`); err != nil {
		t.Fatalf("the string's maximum length: %v", err)
	}
	// Put known values in first, with the gate on, so there is something a refused write could change.
	for cfg, body := range map[string]string{
		`"address":"DB2.DBW52","dataType":"int16"`:  `{"payload":11}`,
		`"address":"DB2.DBX54.0","dataType":"bool"`: `{"payload":true}`,
		`"address":"DB2.DBB40","dataType":"string"`: `{"payload":"ab"}`,
	} {
		if err := s7WriteOnce(t, svc, cfg, body); err != nil {
			t.Fatalf("%s: %v", cfg, err)
		}
	}
	w.SetEnabled(false)
	for cfg, body := range map[string]string{
		`"address":"DB2.DBW52","dataType":"int16"`:  `{"payload":99}`,
		`"address":"DB2.DBX54.0","dataType":"bool"`: `{"payload":false}`,
		`"address":"DB2.DBB40","dataType":"string"`: `{"payload":"zz"}`,
	} {
		err := s7WriteOnce(t, svc, cfg, body)
		if !errors.Is(err, gate.ErrNotSent) || !errors.Is(err, gate.ErrWritesDisabled) {
			t.Fatalf("%s: want a refusal, got %v", cfg, err)
		}
	}
	if got := s7Read1(t, svc, `"address":"DB2.DBW52","dataType":"int16"`); got != 11.0 {
		t.Fatalf("a refused number reached the CPU: %v", got)
	}
	if got := s7Read1(t, svc, `"address":"DB2.DBX54.0","dataType":"bool"`); got != true {
		t.Fatalf("a refused bit reached the CPU: %v", got)
	}
	if got := s7Read1(t, svc, `"address":"DB2.DBB40","dataType":"string"`); got != "ab" {
		t.Fatalf("a refused string reached the CPU: %v", got)
	}
	refused := 0
	for _, r := range auditRows(t, db) {
		if r.ok.Int64 == 0 && strings.HasPrefix(r.errText, "refused:") {
			refused++
		}
	}
	if refused != 3 {
		t.Fatalf("each refusal is on record as one, got %d", refused)
	}
	w.SetEnabled(true)
	if err := s7WriteOnce(t, svc, `"address":"DB2.DBW52","dataType":"int16"`, `{"payload":12}`); err != nil {
		t.Fatalf("switched on, the write goes: %v", err)
	}
}

func TestAnS7TargetsRangeAndItsOffSwitchAreHonoured(t *testing.T) {
	addr := requireEnv(t, "HOTLOOP_FLOW_TEST_S7")
	svc, done := s7Live(t, addr, "")
	defer done()
	db, _ := gateRig(t, true)
	const cfg = `"address":"DB2.DBW58","dataType":"int16"`

	if err := s7WriteOnce(t, svc, cfg, `{"payload":5}`); err != nil { // arms DB2.DBW58
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE write_tag SET has_range = 1, min_value = 0, max_value = 400`); err != nil {
		t.Fatal(err)
	}
	if err := s7WriteOnce(t, svc, cfg, `{"payload":500}`); !errors.Is(err, gate.ErrOutOfRange) {
		t.Fatalf("out of range must be refused: %v", err)
	}
	if got := s7Read1(t, svc, cfg); got != 5.0 {
		t.Fatalf("the refused value reached the CPU: %v", got)
	}
	if _, err := db.Exec(`UPDATE write_tag SET writable = 0`); err != nil {
		t.Fatal(err)
	}
	if err := s7WriteOnce(t, svc, cfg, `{"payload":6}`); !errors.Is(err, gate.ErrTagNotWritable) {
		t.Fatalf("a switched-off target must be refused: %v", err)
	}
	if n := len(auditRows(t, db)); n != 3 {
		t.Fatalf("every attempt is on record, got %d rows", n)
	}
}
