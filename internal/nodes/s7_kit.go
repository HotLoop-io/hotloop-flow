package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/HotLoop-io/hotloop-flow/internal/writegate"
	"github.com/HotLoop-io/hotloop/driverkit"
)

// The S7 nodes talk to a CPU through HotLoop's own S7 driver, the one Gateway
// polls it with, by way of driverkit. The socket, the ISO and S7 framing, the
// request planning and the decoding of a number are the driver's.
//
// Four things stay in Flow on purpose. A 64 bit integer travels as eight raw
// bytes and is decoded here, because the driver hands a reading back as a double
// and a flow needs the exact number past 2^53. A STRING is read and written as
// bytes, because the room it has is whatever the PLC says in its first byte. A
// number is encoded here before it is sent, with the wording an operator already
// knows for a value that does not fit. And every write is checked by the write
// gate before anything is sent.

// s7Link is how one config node opens its connection.
type s7Link struct {
	addr       string
	rack, slot int
	timeout    time.Duration
}

// open connects. The connection is the one Flow has always made: as a PG
// (connection type 1), with the slot exactly as the config says, kept open for
// as long as it works.
func (l s7Link) open(ctx context.Context) (*driverkit.Session, error) {
	raw, err := json.Marshal(driverkit.S7Config{
		Rack: l.rack, Slot: l.slot, SlotSet: true,
		ConnectType: 1,
		NoIdleClose: true,
		// One read covers what a node reads in one go, the same ceiling the
		// nodes check before they get here.
		MaxBlock: s7MaxBytes,
	})
	if err != nil {
		return nil, err
	}
	return driverkit.Open(ctx, driverkit.ProtoS7comm, driverkit.Config{
		DeviceID: "flow",
		Address:  l.addr,
		Timeout:  l.timeout,
		Protocol: raw,
	})
}

// s7Conn is one live connection, for one request.
type s7Conn struct {
	s *driverkit.Session
	// device names the CPU (host:port, rack and slot) and actor the flow and node that is using it, for the audit row of a write.
	device, actor string
}

// s7AreaName is the driver's name for the area an address is in.
func s7AreaName(a s7Addr) string {
	switch a.area {
	case 'D':
		return "db" + strconv.Itoa(a.db)
	case 'M':
		return "m"
	case 'I':
		return "i"
	}
	return "q"
}

func (c *s7Conn) readBytes(a s7Addr, at, n int) ([]byte, error) {
	return c.s.ReadBytes(context.Background(), s7AreaName(a), at, n)
}

// exactInt is a type whose reading would lose digits as a double.
func (t s7Type) exactInt() bool { return t.size == 8 && (t.kind == 'u' || t.kind == 'i') }

// s7DriverType is the driver's name for a number type.
func s7DriverType(t s7Type) string {
	switch t.kind {
	case 'u':
		return map[int]string{1: "byte", 2: "word", 4: "dword"}[t.size]
	case 'i':
		return map[int]string{1: "sint", 2: "int", 4: "dint"}[t.size]
	}
	return map[int]string{4: "real", 8: "lreal"}[t.size]
}

// readTyped reads qty numbers of type t from the address on, one after another.
func (c *s7Conn) readTyped(a s7Addr, t s7Type, qty int) ([]any, error) {
	area := s7AreaName(a)
	tags := make([]driverkit.Tag, qty)
	for i := range tags {
		tags[i] = driverkit.Tag{
			Name:     strconv.Itoa(i),
			Address:  area + ":" + strconv.Itoa(a.byteAt+i*t.size) + ":" + s7DriverType(t),
			DataType: "float", Enabled: true,
		}
	}
	vals, err := c.s.ReadTags(context.Background(), tags)
	if err != nil {
		return nil, err
	}
	by := make(map[string]driverkit.TagValue, len(vals))
	for _, v := range vals {
		if !v.IsGood() {
			return nil, fmt.Errorf("the driver marked %s bad: %s", v.TagName, v.Reason)
		}
		by[v.TagName] = v
	}
	out := make([]any, qty)
	for i := range out {
		v, ok := by[strconv.Itoa(i)]
		if !ok {
			return nil, fmt.Errorf("asked for %d values and got %d", qty, len(by))
		}
		out[i] = v.Value
	}
	return out, nil
}

// writeBits sets bits from the one the address names, changing only those bits.
func (c *s7Conn) writeBits(ctx context.Context, a s7Addr, bits []bool) error {
	addr := s7AreaName(a) + ":" + strconv.Itoa(a.byteAt) + "." + strconv.Itoa(a.bit) + ":bool"
	return c.s.WriteBits(ctx, driverkit.Tag{Name: "w", Address: addr, Enabled: true, Writable: true}, bits)
}

// gated makes one write request, through the write gate when one is installed
// (every running Flow installs it at start). The gate checks the master switch,
// the target's writable flag and range, records the attempt before the value is
// sent and its outcome after, and a refusal comes back as an error that says
// why, without anything reaching the equipment.
func (c *s7Conn) gated(a s7Addr, items []any, send func(ctx context.Context) error) error {
	w := writeGate.Load()
	if w == nil {
		return send(context.Background())
	}
	shown := make([]string, len(items))
	for i, it := range items {
		shown[i] = fmt.Sprint(it)
	}
	req := writegate.Request{Device: c.device, Tag: a.text, Actor: c.actor, Display: shown[0]}
	if len(items) == 1 {
		switch v := items[0].(type) {
		case bool:
			f := 0.0
			if v {
				f = 1
			}
			req.Number = &f
		default:
			if f, ok := asFloat(v); ok {
				req.Number = &f
			}
		}
	} else {
		req.Display = "[" + strings.Join(shown, " ") + "]"
	}
	return w.Do(context.Background(), req, send)
}
