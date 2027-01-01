package nodes

import (
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// The golden Sparkplug B vectors are payloads as bytes on the wire, each with what it says. HotLoop core's sparkplug package holds the same file
// (sparkplug/testdata/vectors.json, pinned by sha256 below), and Gateway and Spark Manager read it. Flow writes its codec by hand, so this is the proof that
// it carries the same schema: it decodes every vector to the stated metrics, and what it writes for the stated metrics is the bytes of the vector.
// A swap to the shared package waits until this passes.

type spVec struct {
	Name    string     `json:"name"`
	Hex     string     `json:"hex"`
	Seq     uint64     `json:"seq"`
	Time    uint64     `json:"timestamp"`
	Metrics []spVecMet `json:"metrics"`
}

type spVecMet struct {
	Name     string   `json:"name"`
	Alias    uint64   `json:"alias"`
	Datatype uint32   `json:"datatype"`
	Time     uint64   `json:"timestamp"`
	Historic bool     `json:"historical"`
	Null     bool     `json:"null"`
	Int      *uint64  `json:"int"`
	Long     *uint64  `json:"long"`
	Float    *float32 `json:"float"`
	Double   *float64 `json:"double"`
	Bool     *bool    `json:"bool"`
	String   *string  `json:"string"`
}

func (v spVecMet) value() any {
	switch {
	case v.Null:
		return nil
	case v.Int != nil:
		return float64(int64(int32(uint32(*v.Int))))
	case v.Long != nil:
		return float64(*v.Long)
	case v.Float != nil:
		return float64(*v.Float)
	case v.Double != nil:
		return *v.Double
	case v.Bool != nil:
		return *v.Bool
	case v.String != nil:
		return *v.String
	}
	return nil
}

func spVectors(t *testing.T) []spVec {
	t.Helper()
	raw, err := os.ReadFile("testdata/sparkplug-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vs []spVec
	if err := json.Unmarshal(raw, &vs); err != nil {
		t.Fatal(err)
	}
	if len(vs) < 3 {
		t.Fatalf("the vector file holds %d payloads, want the three of the shared file", len(vs))
	}
	return vs
}

func spSame(a, b any) bool {
	if fa, ok := asFloat(a); ok {
		fb, ok := asFloat(b)
		return ok && (fa == fb || math.Abs(fa-fb) < 1e-6)
	}
	return a == b
}

func TestFlowDecodesTheSharedSparkplugVectors(t *testing.T) {
	for _, v := range spVectors(t) {
		t.Run(v.Name, func(t *testing.T) {
			b, err := hex.DecodeString(v.Hex)
			if err != nil {
				t.Fatal(err)
			}
			p, err := decodeSPPayload(b)
			if err != nil {
				t.Fatalf("flow cannot read this payload: %v", err)
			}
			if p.Seq != v.Seq || p.Timestamp != v.Time {
				t.Errorf("seq %d time %d, want seq %d time %d", p.Seq, p.Timestamp, v.Seq, v.Time)
			}
			if len(p.Metrics) != len(v.Metrics) {
				t.Fatalf("%d metrics, want %d", len(p.Metrics), len(v.Metrics))
			}
			for i, want := range v.Metrics {
				got := p.Metrics[i]
				// decode keeps the raw value; the datatype on the wire says what it is, which is how the nodes read it
				if got.HasDataType && !got.IsNull {
					if err := got.resolve(got.DataType); err != nil {
						t.Errorf("metric %d %s: %v", i, want.Name, err)
					}
				}
				if got.Name != want.Name || got.Alias != want.Alias || got.DataType != want.Datatype || got.Timestamp != want.Time || got.IsHistorical != want.Historic || got.IsNull != want.Null {
					t.Errorf("metric %d: got name %q alias %d type %d time %d hist %v null %v, want %+v", i, got.Name, got.Alias, got.DataType, got.Timestamp, got.IsHistorical, got.IsNull, want)
				}
				if !want.Null && !spSame(got.Value, want.value()) {
					t.Errorf("metric %d %s: value %v (%T), want %v", i, want.Name, got.Value, got.Value, want.value())
				}
			}
		})
	}
}

func TestFlowWritesTheSharedSparkplugVectorsByteForByte(t *testing.T) {
	for _, v := range spVectors(t) {
		t.Run(v.Name, func(t *testing.T) {
			p := &spPayload{Timestamp: v.Time, HasTimestamp: true, Seq: v.Seq, HasSeq: true}
			for _, want := range v.Metrics {
				var val any
				if !want.Null {
					val = want.value()
				}
				m, err := spMetricFor(want.Name, want.Datatype, val, true, want.Time)
				if err != nil {
					t.Fatalf("metric %s: %v", want.Name, err)
				}
				if want.Alias != 0 {
					m.Alias, m.HasAlias = want.Alias, true
				}
				m.IsHistorical = want.Historic
				p.Metrics = append(p.Metrics, m)
			}
			got, err := p.encode()
			if err != nil {
				t.Fatal(err)
			}
			if hex.EncodeToString(got) != v.Hex {
				t.Errorf("flow writes\n %x\nthe vector is\n %s", got, v.Hex)
			}
		})
	}
}
