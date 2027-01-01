package nodes

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
)

// The spec vectors are Sparkplug B payloads that no HotLoop encoder made: they are built with Google's protobuf runtime for Python from the Eclipse Sparkplug
// sparkplug_b.proto, with arrays packed the way the specification's own reference encoders pack them (testdata/gen_spec_vectors.py says how, and is the
// file that writes testdata/sparkplug-spec-vectors.json). They hold what the scalar vectors do not: a DataSet, a Template with a definition and an instance,
// every array datatype, null values and the historical and transient flags. This is HotLoop core's sparkplug/testdata/spec-vectors.json, the same file.
// Flow keeps its hand codec only while it passes all of them.

type specVec struct {
	Name    string           `json:"name"`
	Hex     string           `json:"hex"`
	Seq     uint64           `json:"seq"`
	Time    uint64           `json:"timestamp"`
	Metrics []map[string]any `json:"metrics"`
}

func specVectors(t *testing.T) []specVec {
	t.Helper()
	raw, err := os.ReadFile("testdata/sparkplug-spec-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vs []specVec
	if err := json.Unmarshal(raw, &vs); err != nil {
		t.Fatal(err)
	}
	if len(vs) != 4 {
		t.Fatalf("the spec vector file holds %d payloads, want 4", len(vs))
	}
	return vs
}

// specSame compares what a vector states with what Flow decoded, numbers as numbers whatever their Go type.
func specSame(want, got any) bool {
	switch w := want.(type) {
	case []any:
		g, ok := spList(got)
		if !ok || len(g) != len(w) {
			return false
		}
		for i := range w {
			if !specSame(w[i], g[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return false
		}
		for k, wv := range w {
			if !specSame(wv, g[k]) {
				return false
			}
		}
		return true
	case string, bool:
		return reflect.DeepEqual(want, got)
	case float64:
		return spSame(want, got)
	case nil:
		return got == nil
	}
	return false
}

// specMetric says what is wrong, if anything, with one decoded metric against what the vector states.
func specMetric(want map[string]any, got *spMetric) string {
	num := func(k string) uint64 { f, _ := want[k].(float64); return uint64(f) }
	flag := func(k string) bool { b, _ := want[k].(bool); return b }
	if got.Name != want["name"] || uint64(got.DataType) != num("datatype") {
		return fmt.Sprintf("name %q type %d, want %v %v", got.Name, got.DataType, want["name"], want["datatype"])
	}
	if got.Alias != num("alias") || got.Timestamp != num("timestamp") || got.IsHistorical != flag("historical") || got.IsTransient != flag("transient") || got.IsNull != flag("null") {
		return fmt.Sprintf("alias %d time %d hist %v transient %v null %v, want %v", got.Alias, got.Timestamp, got.IsHistorical, got.IsTransient, got.IsNull, want)
	}
	if got.IsNull {
		return ""
	}
	switch {
	case want["value"] != nil:
		if !specSame(want["value"], got.Value) {
			return fmt.Sprintf("value %v (%T), want %v", got.Value, got.Value, want["value"])
		}
	case want["array"] != nil:
		if !specSame(want["array"], got.Value) {
			return fmt.Sprintf("array %v (%T), want %v", got.Value, got.Value, want["array"])
		}
	case want["dataset"] != nil:
		if !specSame(want["dataset"], got.Value) {
			return fmt.Sprintf("dataset %v, want %v", got.Value, want["dataset"])
		}
	case want["template"] != nil:
		wt := want["template"].(map[string]any)
		gt, _ := got.Value.(map[string]any)
		for _, k := range []string{"version", "isDefinition"} {
			if !specSame(wt[k], gt[k]) {
				return fmt.Sprintf("template %s %v, want %v", k, gt[k], wt[k])
			}
		}
		if ref, _ := wt["templateRef"].(string); ref != "" && !specSame(ref, gt["templateRef"]) {
			return fmt.Sprintf("template ref %v, want %v", gt["templateRef"], ref)
		}
		wm, _ := wt["metrics"].([]any)
		gm, _ := spList(gt["metrics"])
		if len(wm) != len(gm) {
			return fmt.Sprintf("template has %d metrics, want %d", len(gm), len(wm))
		}
		for i := range wm {
			w := wm[i].(map[string]any)
			g := gm[i].(map[string]any)
			if g["name"] != w["name"] || !specSame(w["value"], g["value"]) || g["type"] != spTypeName(uint32(w["datatype"].(float64))) {
				return fmt.Sprintf("template metric %d is %v, want %v", i, g, w)
			}
		}
		wp, _ := wt["parameters"].([]any)
		gp, _ := spList(gt["parameters"])
		if len(wp) != len(gp) {
			return fmt.Sprintf("template has %d parameters, want %d", len(gp), len(wp))
		}
		for i := range wp {
			w := wp[i].(map[string]any)
			g := gp[i].(map[string]any)
			if g["name"] != w["name"] || !specSame(w["value"], g["value"]) || g["type"] != spTypeName(uint32(w["datatype"].(float64))) {
				return fmt.Sprintf("template parameter %d is %v, want %v", i, g, w)
			}
		}
	}
	return ""
}

func TestFlowDecodesTheSpecSparkplugVectors(t *testing.T) {
	for _, v := range specVectors(t) {
		t.Run(v.Name, func(t *testing.T) {
			b, err := hex.DecodeString(v.Hex)
			if err != nil {
				t.Fatal(err)
			}
			p, err := decodeSPPayload(b)
			if err != nil {
				t.Fatalf("flow cannot read this payload: %v", err)
			}
			if p.Seq != v.Seq || p.Timestamp != v.Time || len(p.Metrics) != len(v.Metrics) {
				t.Fatalf("seq %d time %d metrics %d, want seq %d time %d metrics %d", p.Seq, p.Timestamp, len(p.Metrics), v.Seq, v.Time, len(v.Metrics))
			}
			for i, want := range v.Metrics {
				got := p.Metrics[i]
				if got.HasDataType && !got.IsNull {
					if err := got.resolve(got.DataType); err != nil {
						t.Errorf("metric %d %v: %v", i, want["name"], err)
						continue
					}
				}
				if msg := specMetric(want, got); msg != "" {
					t.Errorf("metric %d %v: %s", i, want["name"], msg)
				}
			}
		})
	}
}

// What Flow writes for the metrics a vector states is read back by Flow to the same metrics. The bytes are logged, so the spec's own runtime can read them too. A difference from the vector's bytes that is only a timestamp Flow adds to a Template member, or a false flag it writes out, is
// not a difference in what they say.
func TestFlowWritesTheSpecSparkplugVectorsSoTheyReadBack(t *testing.T) {
	for _, v := range specVectors(t) {
		t.Run(v.Name, func(t *testing.T) {
			p := &spPayload{Timestamp: v.Time, HasTimestamp: true, Seq: v.Seq, HasSeq: true}
			for _, want := range v.Metrics {
				dt := uint32(want["datatype"].(float64))
				var val any
				switch {
				case want["null"] == true:
					val = nil
				case want["value"] != nil:
					val = want["value"]
				case want["array"] != nil:
					val = want["array"]
				case want["dataset"] != nil:
					val = want["dataset"]
				case want["template"] != nil:
					tm := map[string]any{}
					for k, x := range want["template"].(map[string]any) {
						tm[k] = x
					}
					ms := []any{}
					for _, m := range tm["metrics"].([]any) {
						mm := map[string]any{"name": m.(map[string]any)["name"], "type": spTypeName(uint32(m.(map[string]any)["datatype"].(float64))), "value": m.(map[string]any)["value"]}
						ms = append(ms, mm)
					}
					tm["metrics"] = ms
					ps := []any{}
					for _, q := range tm["parameters"].([]any) {
						qq := map[string]any{"name": q.(map[string]any)["name"], "type": spTypeName(uint32(q.(map[string]any)["datatype"].(float64))), "value": q.(map[string]any)["value"]}
						ps = append(ps, qq)
					}
					tm["parameters"] = ps
					val = tm
				}
				ts, _ := want["timestamp"].(float64)
				m, err := spMetricFor(want["name"].(string), dt, val, true, uint64(ts))
				if err != nil {
					t.Fatalf("metric %v: %v", want["name"], err)
				}
				if a, ok := want["alias"].(float64); ok {
					m.Alias, m.HasAlias = uint64(a), true
				}
				m.IsHistorical, _ = want["historical"].(bool)
				m.IsTransient, _ = want["transient"].(bool)
				p.Metrics = append(p.Metrics, m)
			}
			got, err := p.encode()
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("FLOWBYTES %s", hex.EncodeToString(got))
			if hex.EncodeToString(got) == v.Hex {
				return // byte for byte the spec runtime's own
			}
			q, err := decodeSPPayload(got)
			if err != nil {
				t.Fatalf("flow cannot read what it wrote: %v", err)
			}
			for i, want := range v.Metrics {
				m := q.Metrics[i]
				if m.HasDataType && !m.IsNull {
					if err := m.resolve(m.DataType); err != nil {
						t.Fatal(err)
					}
				}
				if msg := specMetric(want, m); msg != "" {
					t.Errorf("metric %d %v written and read back: %s", i, want["name"], msg)
				}
			}
		})
	}
}
