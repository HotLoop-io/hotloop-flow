package diagram

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/HotLoop-io/hotloop-flow/internal/engine"
	"github.com/HotLoop-io/hotloop-flow/internal/vi"
)

// A real VI's case structure runs the way LabVIEW's does. AssessRectangle.vi (NI's icon editor) has a
// case structure whose cases are the selector values 0, 2, 4 and 8, all one body, and a default body,
// with one value going in and one coming out. The importer writes it as a dia-case with those cases
// and tunnels. The body of those cases adds a cluster constant to the value that comes in (the reader now
// gives it as the list of its elements), and the test swaps that one node for the number 5. What is under
// test is the structure the importer wrote (selector, case names, default, tunnels), and the swap is
// the test's.
func TestAnImportedCaseStructureChoosesItsBodyAndPassesItsTunnels(t *testing.T) {
	raw, err := os.ReadFile("../vi/testdata/AssessRectangle.vi")
	if err != nil {
		t.Fatal(err)
	}
	in, err := vi.Read(raw, "AssessRectangle.vi")
	if err != nil {
		t.Fatal(err)
	}
	all := in.Flows()
	var cas map[string]any
	for _, n := range all {
		if n["type"] == "dia-case" {
			cas = n
		}
	}
	if cas == nil {
		t.Fatal("the case structure did not come across as a case structure")
	}
	var cases map[string]string
	if err := json.Unmarshal([]byte(cas["cases"].(string)), &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 4 || cases["0"] == "" || cases["0"] != cases["2"] || cases["2"] != cases["4"] || cases["4"] != cases["8"] {
		t.Fatalf("cases %v, want 0, 2, 4 and 8 on one body", cases)
	}
	def, _ := cas["default"].(string)
	if def == "" || def == cases["0"] {
		t.Fatalf("default %q is not the other body (%q)", def, cases["0"])
	}
	if cas["ins"] != "in1" || cas["outs"] != "out1" {
		t.Fatalf("tunnels %v and %v, want one in and one out", cas["ins"], cas["outs"])
	}
	// the case structure alone, with its two bodies, and the values to run it with
	var entries []map[string]any
	entries = append(entries, map[string]any{"id": "main", "type": "tab", "label": "main", "disabled": false, "info": "", engine.DiagramKey: map[string]any{}})
	for _, n := range all {
		if n["id"] == cases["0"] || n["id"] == def {
			entries = append(entries, n)
		}
		if z, _ := n["z"].(string); z == cases["0"] || z == def {
			if v, _ := n["value"].(string); n["type"] == "dia-lv" || n["type"] == "dia-const" && strings.HasPrefix(v, "[") {
				// the cluster constant the add takes (it used to arrive as a LabVIEW node and now arrives as the list
				// of its elements, which the add adds to each of), swapped for the number 5 so this test stays about
				// the case structure's plumbing
				n["type"], n["value"] = "dia-const", "5"
				delete(n, "lvclass")
				delete(n, "inputs")
				delete(n, "outputs")
			}
			entries = append(entries, n)
		}
	}
	cas["z"] = "main"
	cas["wires"] = []any{[]any{"ind"}, []any{}, []any{}}
	cas["ew_in"] = []any{[]any{"value"}, []any{}, []any{}}
	entries = append(entries, cas,
		map[string]any{"id": "sel", "type": "dia-const", "z": "main", "value": "3", "wires": []any{[]any{"vi-assessrectangle-bd-n424"}}, "ew_in": []any{[]any{"selector"}}},
		map[string]any{"id": "val", "type": "dia-const", "z": "main", "value": "10", "wires": []any{[]any{"vi-assessrectangle-bd-n424"}}, "ew_in": []any{[]any{"in1"}}},
		map[string]any{"id": "ind", "type": "dia-indicator", "z": "main", "wires": []any{}},
	)
	if cas["id"] != "vi-assessrectangle-bd-n424" {
		t.Fatalf("the structure is %v, the test wires %s", cas["id"], "vi-assessrectangle-bd-n424")
	}
	k := 5.0
	for _, tc := range []struct {
		sel  string
		want float64
		body string
	}{
		{"3", 10, "the default body passes its value through"},
		{"4", 10 + k, "the body of case 4 runs the add"},
		{"0", 10 + k, "the body of case 0 runs the add"},
	} {
		for _, e := range entries {
			if e["id"] == "sel" {
				e["value"] = tc.sel
			}
		}
		b, _ := json.Marshal(entries)
		flows, err := engine.ParseFlows(b)
		if err != nil {
			t.Fatal(err)
		}
		m := NewManager(nil)
		t.Cleanup(m.Close)
		m.Apply(flows)
		if d, ok := m.Diagram("main"); !ok {
			t.Fatal("no main diagram")
		} else {
			for _, p := range d.Problems {
				t.Fatalf("selector %s: %s", tc.sel, p)
			}
		}
		r, err := m.Start("main", StartOptions{})
		if err != nil {
			t.Fatalf("selector %s: %v", tc.sel, err)
		}
		<-r.Done()
		if st, err := r.State(); st != StateDone {
			t.Fatalf("selector %s: state %s, %v", tc.sel, st, err)
		}
		got := lastOn(t, r, "main/vi-assessrectangle-bd-n424.out1>ind.value")
		if g, ok := got.(float64); !ok || g != tc.want {
			t.Errorf("selector %s: %s: got %v, want %v", tc.sel, tc.body, got, tc.want)
		}
	}
}
