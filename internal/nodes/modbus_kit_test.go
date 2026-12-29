package nodes

import (
	"fmt"
	"math"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/simonvetter/modbus"
)

// The parity tests hold the shared driver to what Flow's own register code has
// always produced. Flow's decodeModbusWords and encodeModbusValue are the
// oracle: every type, every order and a spread of values go through a real
// Modbus server twice, once the way Flow always did it and once through the
// driver, and the registers on the wire and the numbers read back have to match
// bit for bit.

type paritySlave struct {
	mu      sync.Mutex
	holding map[uint16]uint16
	coils   map[uint16]bool
	writes  int // write requests the server saw
}

func (s *paritySlave) HandleHoldingRegisters(req *modbus.HoldingRegistersRequest) ([]uint16, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]uint16, req.Quantity)
	if req.IsWrite {
		s.writes++
	}
	for i := range out {
		a := req.Addr + uint16(i)
		if req.IsWrite {
			s.holding[a] = req.Args[i]
		}
		out[i] = s.holding[a]
	}
	return out, nil
}
func (s *paritySlave) HandleInputRegisters(r *modbus.InputRegistersRequest) ([]uint16, error) {
	return s.HandleHoldingRegisters(&modbus.HoldingRegistersRequest{Addr: r.Addr, Quantity: r.Quantity})
}
func (s *paritySlave) HandleCoils(req *modbus.CoilsRequest) ([]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]bool, req.Quantity)
	if req.IsWrite {
		s.writes++
	}
	for i := range out {
		a := req.Addr + uint16(i)
		if req.IsWrite {
			s.coils[a] = req.Args[i]
		}
		out[i] = s.coils[a]
	}
	return out, nil
}
func (s *paritySlave) HandleDiscreteInputs(r *modbus.DiscreteInputsRequest) ([]bool, error) {
	return s.HandleCoils(&modbus.CoilsRequest{Addr: r.Addr, Quantity: r.Quantity})
}

func startParity(t *testing.T) (*paritySlave, *mbConn) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback")
	}
	addr := l.Addr().String()
	_ = l.Close()
	s := &paritySlave{holding: map[uint16]uint16{}, coils: map[uint16]bool{}}
	srv, err := modbus.NewServer(&modbus.ServerConfiguration{URL: "tcp://" + addr, Timeout: 10 * time.Second, MaxClients: 4}, s)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	sess, err := mbLink{url: "tcp://" + addr, timeout: 2 * time.Second, unit: 1}.open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)
	return s, &mbConn{s: sess, device: "sim/unit1", actor: "flow:test/node"}
}

var parityOrders = []struct{ little, low bool }{{false, false}, {false, true}, {true, false}, {true, true}}

// A value fit for every type: it is whole, positive and small, so it is also a
// legal uint16.
var parityValues = map[string][]any{
	"uint16":  {0.0, 1.0, 255.0, 256.0, 43981.0, 65535.0},
	"int16":   {-32768.0, -1.0, 0.0, 1.0, 258.0, 32767.0},
	"uint32":  {0.0, 1.0, 65536.0, 305419896.0, 4294967295.0},
	"int32":   {-2147483648.0, -1.0, 0.0, 16909060.0, 2147483647.0},
	"float32": {0.0, 1.5, -2.25, 12.5, 123456.789, 3.4e38, math.Inf(1)},
	"float64": {0.0, 1.5, -2.25, 12.5, 1.0 / 3.0, 1.7976931348623157e308},
}

// What the driver writes is what Flow's encoder wrote, and what it reads back
// is what Flow's decoder reads from the same registers.
func TestSharedDriverMatchesFlowsRegisterCodeForEveryTypeAndOrder(t *testing.T) {
	slave, c := startParity(t)
	for name, vals := range parityValues {
		typ := modbusTypes[name]
		for _, o := range parityOrders {
			for _, v := range vals {
				label := fmt.Sprintf("%s little=%v low=%v %v", name, o.little, o.low, v)
				want, err := encodeModbusValue(v, typ, o.little, o.low)
				if err != nil {
					t.Fatalf("%s: flow's own encoder refused it: %v", label, err)
				}
				if err := c.writeTyped(100, []any{v}, want, typ, o.little, o.low); err != nil {
					t.Fatalf("%s: driver write: %v", label, err)
				}
				slave.mu.Lock()
				for i, w := range want {
					if got := slave.holding[100+uint16(i)]; got != w {
						slave.mu.Unlock()
						t.Fatalf("%s: register %d holds %#04x, flow's encoder says %#04x", label, 100+i, got, w)
					}
				}
				slave.mu.Unlock()

				wantRead, err := decodeModbusWords(want, typ, o.little, o.low)
				if err != nil {
					t.Fatal(err)
				}
				got, err := c.readTyped("holding", 100, 1, typ, o.little, o.low)
				if err != nil {
					t.Fatalf("%s: driver read: %v", label, err)
				}
				if !sameNumber(got[0], wantRead[0]) {
					t.Fatalf("%s: driver reads %v, flow's decoder reads %v", label, got[0], wantRead[0])
				}
			}
		}
	}
}

func sameNumber(a, b any) bool {
	x, ok1 := a.(float64)
	y, ok2 := b.(float64)
	if ok1 && ok2 {
		return x == y || math.IsNaN(x) && math.IsNaN(y)
	}
	return a == b
}

// The Shepherd Boy Farms layout: a float32 with the high word second, a signed
// ice bank value, and a run of registers read as an array, in one request each.
func TestSharedDriverReadsTheFreezeDryerLayout(t *testing.T) {
	slave, c := startParity(t)
	slave.mu.Lock()
	slave.holding[10], slave.holding[11] = 0x0000, 0x4148 // 12.5, CDAB
	slave.holding[20] = 0xFF38                            // -200
	for i := 0; i < 6; i++ {
		slave.holding[uint16(30+i)] = uint16(100 + i)
	}
	slave.mu.Unlock()

	v, err := c.readTyped("holding", 10, 1, modbusTypes["float32"], false, true)
	if err != nil || v[0] != 12.5 {
		t.Fatalf("float32 CDAB = %v, %v; want 12.5", v, err)
	}
	v, err = c.readTyped("holding", 20, 1, modbusTypes["int16"], false, false)
	if err != nil || v[0] != -200.0 {
		t.Fatalf("int16 = %v, %v; want -200", v, err)
	}
	v, err = c.readTyped("holding", 30, 6, modbusTypes["uint16"], false, false)
	if err != nil || len(v) != 6 || v[0] != 100.0 || v[5] != 105.0 {
		t.Fatalf("uint16 array = %v, %v", v, err)
	}
}

// A list is one request, the way the library's WriteRegisters always sent it,
// and 64 bit integers past 2^53 stay exact in both directions.
func TestSharedDriverWritesAListInOneRequestAndKeepsBigIntegersExact(t *testing.T) {
	slave, c := startParity(t)
	items := []any{1.5, 2.5, 3.5}
	words := []uint16{}
	for _, it := range items {
		w, _ := encodeModbusValue(it, modbusTypes["float32"], false, false)
		words = append(words, w...)
	}
	if err := c.writeTyped(40, items, words, modbusTypes["float32"], false, false); err != nil {
		t.Fatal(err)
	}
	slave.mu.Lock()
	n := slave.writes
	slave.mu.Unlock()
	if n != 1 {
		t.Fatalf("a list of three floats took %d write requests, want 1", n)
	}

	big := "18446744073709551615"
	w, err := encodeModbusValue(big, modbusTypes["uint64"], false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.writeTyped(60, []any{big}, w, modbusTypes["uint64"], false, false); err != nil {
		t.Fatal(err)
	}
	got, err := c.readTyped("holding", 60, 1, modbusTypes["uint64"], false, false)
	if err != nil || got[0] != big {
		t.Fatalf("uint64 max read back as %v, %v; want the exact string %s", got, err, big)
	}
}

// Coils and discrete inputs go through the driver as one request each way, and
// 2000 bits come back in one read.
func TestSharedDriverMovesCoils(t *testing.T) {
	slave, c := startParity(t)
	if err := c.WriteCoils(8, []bool{true, false, true}); err != nil {
		t.Fatal(err)
	}
	slave.mu.Lock()
	ok := slave.coils[8] && !slave.coils[9] && slave.coils[10] && slave.writes == 1
	slave.mu.Unlock()
	if !ok {
		t.Fatal("three coils did not land as one write")
	}
	bs, err := c.ReadCoils(0, 2000)
	if err != nil || len(bs) != 2000 || !bs[8] || bs[9] || !bs[10] {
		t.Fatalf("2000 coils read = %d bits, %v", len(bs), err)
	}
}

// The test is only worth having if it fails when the orders disagree: asking
// the driver for the other word order than Flow encoded reads a different float.
func TestParityTestSeesAWordOrderMixUp(t *testing.T) {
	slave, c := startParity(t)
	typ := modbusTypes["float32"]
	words, _ := encodeModbusValue(12.5, typ, false, false) // ABCD
	slave.mu.Lock()
	slave.holding[5], slave.holding[6] = words[0], words[1]
	slave.mu.Unlock()
	got, err := c.readTyped("holding", 5, 1, typ, false, true) // CDAB
	if err != nil {
		t.Fatal(err)
	}
	if got[0] == 12.5 {
		t.Fatal("a swapped word order read the same number, so the parity test could not tell")
	}
}
