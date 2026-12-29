package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/HotLoop-io/hotloop-flow/internal/engine"
	"github.com/HotLoop-io/hotloop-flow/internal/writegate"
	"github.com/HotLoop-io/hotloop/driverkit"
	"github.com/simonvetter/modbus"
)

// The Modbus nodes talk to a device through HotLoop's own Modbus driver, the one
// Gateway polls it with, by way of driverkit. A register decodes to one answer
// in both products because there is one decoder, and the socket, the block
// planning and the function codes are the driver's too.
//
// Two things stay in Flow on purpose. A 64 bit integer travels as four raw
// registers and is decoded here, because the driver hands a reading back as a
// double and a flow needs the exact number past 2^53. And a write is checked
// here first, with the wording an operator already knows, before anything is
// sent.

// mbLink is how one config node opens its connection.
type mbLink struct {
	url      string
	timeout  time.Duration
	iface    string
	unit     uint8
	baud     uint
	dataBits uint
	stopBits uint
	parity   string // none, even or odd; serial only
	serial   bool
}

// open connects. A refused connection, a name that does not resolve and a
// timeout come back as the errors explainModbus already reads.
func (l mbLink) open() (*driverkit.Session, error) {
	mc := driverkit.ModbusConfig{
		UnitID: l.unit,
		// A read covers what the protocol allows in one request, the same
		// ceilings the nodes check before they get here.
		MaxBlock:         modbusMaxReadWords,
		MaxBitBlock:      modbusMaxReadBits,
		NetworkInterface: l.iface,
	}
	if l.serial {
		mc.Speed, mc.DataBits, mc.StopBits, mc.Parity = l.baud, l.dataBits, l.stopBits, l.parity
		mc.NetworkInterface = ""
	}
	raw, err := json.Marshal(mc)
	if err != nil {
		return nil, err
	}
	return driverkit.Open(context.Background(), driverkit.ProtoModbus, driverkit.Config{
		DeviceID: "flow",
		Address:  l.url,
		Timeout:  l.timeout,
		Protocol: raw,
	})
}

// mbConn is one live connection, set to one request's unit id. The same
// method names the nodes used on the library's client, so the Node-RED nodes
// read as they did.
type mbConn struct {
	s *driverkit.Session
	// device names the equipment this connection is to (host:port and unit), and actor the flow and node that is using it. A write goes through
	// the write gate under both names, so the audit row says what was written, to what and by whom.
	device, actor string
}

// run asks the driver for tags and turns anything but a clean answer into the
// error the library would have returned. The driver reports a request that
// failed as bad readings and an error that wraps the library's own, so
// errors.Is on a device exception or a timeout still works.
func (c *mbConn) read(tags []driverkit.Tag) (map[string]driverkit.TagValue, error) {
	vals, err := c.s.ReadTags(context.Background(), tags)
	if err != nil {
		return nil, err
	}
	out := make(map[string]driverkit.TagValue, len(vals))
	for _, v := range vals {
		if !v.IsGood() {
			return nil, fmt.Errorf("the driver marked %s bad: %s", v.TagName, v.Reason)
		}
		out[v.TagName] = v
	}
	if len(out) != len(tags) {
		return nil, fmt.Errorf("asked for %d values and got %d", len(tags), len(out))
	}
	return out, nil
}

// tagRun is n consecutive points of one type starting at an address, named
// "0" to "n-1" so a reading finds its place.
func tagRun(area string, addr, n int, spec string, step int) []driverkit.Tag {
	tags := make([]driverkit.Tag, n)
	for i := range tags {
		a := area + ":" + strconv.Itoa(addr+i*step)
		if spec != "" {
			a += ":" + spec
		}
		tags[i] = driverkit.Tag{Name: strconv.Itoa(i), Address: a, DataType: "float", Enabled: true}
	}
	return tags
}

func (c *mbConn) ReadCoils(addr, qty uint16) ([]bool, error) { return c.bits("coil", addr, qty) }
func (c *mbConn) ReadDiscreteInputs(addr, qty uint16) ([]bool, error) {
	return c.bits("discrete", addr, qty)
}

func (c *mbConn) bits(area string, addr, qty uint16) ([]bool, error) {
	got, err := c.read(tagRun(area, int(addr), int(qty), "", 1))
	if err != nil {
		return nil, err
	}
	out := make([]bool, qty)
	for i := range out {
		out[i] = got[strconv.Itoa(i)].Value != 0
	}
	return out, nil
}

// ReadRegisters reads raw 16 bit registers, one point each, which the driver
// merges into as few requests as the protocol allows.
func (c *mbConn) ReadRegisters(addr, qty uint16, rt modbus.RegType) ([]uint16, error) {
	area := "holding"
	if rt == modbus.INPUT_REGISTER {
		area = "input"
	}
	got, err := c.read(tagRun(area, int(addr), int(qty), "uint16", 1))
	if err != nil {
		return nil, err
	}
	out := make([]uint16, qty)
	for i := range out {
		out[i] = uint16(got[strconv.Itoa(i)].Value)
	}
	return out, nil
}

func (c *mbConn) WriteCoil(addr uint16, b bool) error { return c.WriteCoils(addr, []bool{b}) }

func (c *mbConn) WriteCoils(addr uint16, bs []bool) error {
	vs := make([]driverkit.Value, len(bs))
	for i, b := range bs {
		vs[i] = driverkit.BoolValue(b)
	}
	return c.writeBlock(driverkit.Tag{Name: "w", Address: "coil:" + strconv.Itoa(int(addr)), Enabled: true, Writable: true}, vs)
}

func (c *mbConn) WriteRegister(addr uint16, w uint16) error {
	return c.WriteRegisters(addr, []uint16{w})
}

func (c *mbConn) WriteRegisters(addr uint16, ws []uint16) error {
	vs := make([]driverkit.Value, len(ws))
	for i, w := range ws {
		vs[i] = driverkit.IntValue(int64(w))
	}
	return c.writeBlock(driverkit.Tag{Name: "w", Address: "holding:" + strconv.Itoa(int(addr)) + ":uint16", Enabled: true, Writable: true}, vs)
}

// modbusLayout is the driver's name for Flow's two order settings. Big and high
// is the standard's ABCD, a low word first is CDAB, little endian registers are
// BADC, and both is DCBA.
func modbusLayout(little, lowFirst bool) string {
	switch {
	case little && lowFirst:
		return "DCBA"
	case little:
		return "BADC"
	case lowFirst:
		return "CDAB"
	}
	return "ABCD"
}

// exactInt is a type whose reading would lose digits as a double.
func (t modbusType) exactInt() bool { return t.name == "uint64" || t.name == "int64" }

// readTyped reads qty values of type t at addr. Coils and discrete inputs come
// back as bools, registers as the numbers decodeModbusWords hands a flow.
func (c *mbConn) readTyped(area string, addr, qty int, t modbusType, little, lowFirst bool) ([]any, error) {
	switch area {
	case "coil", "discrete":
		bs, err := c.bits(area, uint16(addr), uint16(qty))
		if err != nil {
			return nil, err
		}
		return boolsToAny(bs), nil
	}
	if t.exactInt() {
		rt := modbus.HOLDING_REGISTER
		if area == "input" {
			rt = modbus.INPUT_REGISTER
		}
		ws, err := c.ReadRegisters(uint16(addr), uint16(qty*t.words), rt)
		if err != nil {
			return nil, err
		}
		return decodeModbusWords(ws, t, little, lowFirst)
	}
	got, err := c.read(tagRun(area, addr, qty, t.name+":"+modbusLayout(little, lowFirst), t.words))
	if err != nil {
		return nil, err
	}
	out := make([]any, qty)
	for i := range out {
		out[i] = got[strconv.Itoa(i)].Value
	}
	return out, nil
}

// writeTyped writes the items as type t starting at addr, in one request. The
// caller has already checked every item with encodeModbusValue, which is also
// what carries a 64 bit integer, so words is that check's registers.
func (c *mbConn) writeTyped(addr int, items []any, words []uint16, t modbusType, little, lowFirst bool) error {
	if t.exactInt() {
		if len(words) == 1 {
			return c.WriteRegister(uint16(addr), words[0])
		}
		return c.WriteRegisters(uint16(addr), words)
	}
	vs := make([]driverkit.Value, len(items))
	for i, it := range items {
		f, ok := asFloat(it)
		if !ok || math.IsNaN(f) && t.name != "float32" && t.name != "float64" {
			return fmt.Errorf("%v isn't a number, and %s registers hold a number", it, t.name)
		}
		vs[i] = driverkit.FloatValue(f)
	}
	return c.writeBlock(driverkit.Tag{
		Name: "w", Address: "holding:" + strconv.Itoa(addr) + ":" + t.name + ":" + modbusLayout(little, lowFirst),
		Enabled: true, Writable: true,
	}, vs)
}

// writeBlock makes one write request, through the write gate when one is installed (every running Flow installs it at start). The gate checks the
// master switch, the target's writable flag and range, records the attempt before the value is sent and its outcome after, and a refusal comes back
// as an error that says why, without anything reaching the equipment.
func (c *mbConn) writeBlock(tag driverkit.Tag, vs []driverkit.Value) error {
	send := func(ctx context.Context) error { return c.s.WriteBlock(ctx, tag, vs) }
	w := writeGate.Load()
	if w == nil {
		return send(context.Background())
	}
	shown := make([]string, len(vs))
	for i, v := range vs {
		shown[i] = v.Display()
	}
	req := writegate.Request{Device: c.device, Tag: tag.Address, Actor: c.actor, Display: shown[0]}
	if len(vs) == 1 {
		if f, ok := vs[0].AsFloat(); ok {
			req.Number = &f
		}
	} else {
		req.Display = "[" + strings.Join(shown, " ") + "]"
	}
	return w.Do(context.Background(), req, send)
}

// writeGate is the write gate every Modbus write goes through. cmd/hotloop-flow installs it once its state database is open.
var writeGate atomic.Pointer[writegate.Writer]

// SetWriteGate installs the write gate, or removes it with nil.
func SetWriteGate(w *writegate.Writer) { writeGate.Store(w) }

// actorOf names the flow and the node a write comes from, for the audit row.
func actorOf(n *engine.Node) string {
	name := n.Name
	if name == "" {
		name = n.ID
	}
	return "flow:" + n.Z + "/" + name
}
