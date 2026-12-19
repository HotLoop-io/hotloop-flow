package diagram

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/HotLoop-io/hotloop-flow/internal/engine"
	"github.com/HotLoop-io/hotloop-flow/internal/vi"
)

func cpdNodes(t *testing.T, file string) (all []map[string]any, cpd []map[string]any, left int) {
	t.Helper()
	raw, err := os.ReadFile("../vi/testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	in, err := vi.Read(raw, file)
	if err != nil {
		t.Fatal(err)
	}
	all = in.Flows()
	for _, n := range all {
		if n["type"] == "dia-lvfn" {
			if f, _ := n["fn"].(string); len(f) > 4 && f[:4] == "cpd_" {
				cpd = append(cpd, n)
			}
		}
		if n["lvclass"] == "cpdArith" {
			left++
		}
	}
	return
}

// Compound arithmetic mode 8 is Add. The proof is Get Grayscale Value (NI's icon editor): its
// description names the weights 0.2126, 0.7152 and 0.0722 of the three channels, and the node that
// sums the three weighted channels is the one with mode 8. The test runs the imported node on the
// three weighted values of a white pixel and gets 255, the sum of weights that is 1.
func TestACompoundArithmeticAddOfARealVIRuns(t *testing.T) {
	_, cpd, left := cpdNodes(t, "Get_Grayscale_Value.vi")
	if len(cpd) != 1 || left != 0 || cpd[0]["fn"] != "cpd_add" {
		t.Fatalf("got %d compound nodes as functions (%v), %d left as LabVIEW nodes", len(cpd), cpd, left)
	}
	n := cpd[0]
	if n["inputs"] != "in1,in2,in3" || n["outputs"] != "out1" {
		t.Fatalf("terminals %v and %v, want three inputs and one output", n["inputs"], n["outputs"])
	}
	entries := []map[string]any{
		{"id": "main", "type": "tab", "label": "main", "disabled": false, "info": "", engine.DiagramKey: map[string]any{}},
	}
	id := n["id"].(string)
	n["z"] = "main"
	n["wires"] = []any{[]any{"ind"}}
	n["ew_in"] = []any{[]any{"value"}}
	entries = append(entries, n,
		map[string]any{"id": "ind", "type": "dia-indicator", "z": "main", "wires": []any{}},
	)
	// each channel of a white pixel (255) times its weight
	for i, v := range []string{"54.213", "182.376", "18.411"} {
		entries = append(entries, map[string]any{"id": "c" + v, "type": "dia-const", "z": "main", "value": v, "wires": []any{[]any{id}}, "ew_in": []any{[]any{"in" + string(rune('1'+i))}}})
	}
	b, _ := json.Marshal(entries)
	flows, err := engine.ParseFlows(b)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(nil)
	t.Cleanup(m.Close)
	m.Apply(flows)
	d, ok := m.Diagram("main")
	if !ok {
		t.Fatal("no main diagram")
	}
	for _, p := range d.Problems {
		t.Fatal(p)
	}
	r, err := m.Start("main", StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	<-r.Done()
	if st, err := r.State(); st != StateDone {
		t.Fatalf("state %s, %v", st, err)
	}
	got, _ := lastOn(t, r, "main/"+id+".out1>ind.value").(float64)
	if got < 254.99 || got > 255.01 {
		t.Fatalf("the sum of a white pixel's weighted channels is %v, want 255", got)
	}
}

// Modes 10 and 11 are And and Or. The proof, in NI's icon editor: Replace Color feeds "Greater Or
// Equal To 0?" and "Less?" into a node of mode 10, the bounds test of a pixel in the picture, and Check
// for Changes feeds "Not Equal?" results into a node of mode 11 whose output is named "Have Changes".
// Both stay LabVIEW nodes here, because a terminal of theirs is not a plain boolean, and the test says
// so; CreateNewLayer holds nodes of both modes whose terminals all are, and they come in as functions.
func TestCompoundAndOrComeInOnlyWhenEveryTerminalIsABoolean(t *testing.T) {
	_, cpd, left := cpdNodes(t, "Check_for_Changes.vi")
	if len(cpd) != 0 || left != 1 {
		t.Errorf("Check for Changes: %d functions, %d left, want 0 and 1 (one terminal is not a boolean)", len(cpd), left)
	}
	_, cpd, left = cpdNodes(t, "Replace_Color.vi")
	if len(cpd) != 0 || left != 1 {
		t.Errorf("Replace Color: %d functions, %d left, want 0 and 1", len(cpd), left)
	}
	_, cpd, left = cpdNodes(t, "CreateNewLayer.vi")
	and, or := 0, 0
	for _, n := range cpd {
		switch n["fn"] {
		case "cpd_and":
			and++
		case "cpd_or":
			or++
		}
	}
	if and == 0 || or == 0 {
		t.Errorf("CreateNewLayer: %d And and %d Or functions, want some of each", and, or)
	}
}

func TestCompoundArithmeticAnswersAsLabVIEWDoes(t *testing.T) {
	for _, c := range []struct {
		fn   string
		in   []any
		want any
	}{
		{"cpd_add", []any{1.0, 2.0, 3.5}, 6.5},
		{"cpd_add", []any{[]any{1.0, 2.0}, 10.0, nil}, []any{11.0, 12.0}},
		{"cpd_and", []any{true, true, true}, true},
		{"cpd_and", []any{true, false, true}, false},
		{"cpd_or", []any{false, false, true}, true},
		{"cpd_or", []any{false, false, false}, false},
		// an unwired input is left out, as LabVIEW leaves it out
		{"cpd_and", []any{true, nil, true}, true},
	} {
		got, err := lvfns[c.fn](c.in)
		if err != nil {
			t.Fatalf("%s %v: %v", c.fn, c.in, err)
		}
		a, _ := json.Marshal(got[0])
		b, _ := json.Marshal(c.want)
		if string(a) != string(b) {
			t.Errorf("%s %v = %s, want %s", c.fn, c.in, a, b)
		}
	}
	if _, err := lvfns["cpd_or"]([]any{nil, nil}); err == nil {
		t.Error("a compound node with nothing wired answered")
	}
}

// A whole real VI, imported from its file and run: Get Grayscale Value of NI's icon editor. Its one
// call is of Color to RGB.vi, a VI that ships with LabVIEW, which FlowLab runs; every other node is a
// primitive or constant of the file. The answer is the luma of the color by the weights the VI holds
// (0.2126, 0.7152, 0.0722: ITU-R BT.709, the standard weights for red, green and blue), rounded to the
// nearest, so pure red answers 54, pure green 182, pure blue 18 and white 255.
func TestAWholeRealVIImportedFromItsFileRuns(t *testing.T) {
	raw, err := os.ReadFile("../vi/testdata/Get_Grayscale_Value.vi")
	if err != nil {
		t.Fatal(err)
	}
	in, err := vi.Read(raw, "Get Grayscale Value.vi")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		color string
		want  float64
	}{{"16711680", 54}, {"65280", 182}, {"255", 18}, {"16777215", 255}, {"0", 0}} {
		flows := in.Flows()
		for _, n := range flows {
			if n["type"] == "dia-control" {
				n["default"] = c.color
			}
		}
		b, _ := json.Marshal(flows)
		parsed, err := engine.ParseFlows(b)
		if err != nil {
			t.Fatal(err)
		}
		m := NewManager(nil)
		t.Cleanup(m.Close)
		m.Apply(parsed)
		d, ok := m.Diagram("vi-get-grayscale-value-bd")
		if !ok {
			t.Fatal("no diagram")
		}
		for _, p := range d.Problems {
			t.Fatalf("a problem on a VI that should run whole: %s", p)
		}
		r, err := m.Start("vi-get-grayscale-value-bd", StartOptions{})
		if err != nil {
			t.Fatal(err)
		}
		<-r.Done()
		if st, err := r.State(); st != StateDone {
			t.Fatalf("color %s: state %s, %v", c.color, st, err)
		}
		got, _ := lastOn(t, r, "vi-get-grayscale-value-bd/vi-get-grayscale-value-bd-n95.out1>vi-get-grayscale-value-bd-n39.value").(float64)
		if got != c.want {
			t.Errorf("color %s: grayscale value %v, want %v", c.color, got, c.want)
		}
	}
}

// A Multiply and an Xor compound arithmetic node, each built in LabVIEW 2026 Q3 on The Beast
// (internal/vi/testdata/CompoundMultiply.vi and CompoundXor.vi). Multiply takes the constants 3 and 4 and
// LabVIEW's indicator shows 12. Xor takes True and False and LabVIEW's indicator is lit. The node's mode byte
// in the files is 1 and 4, which with the 9 and 12 of the older files makes the modes the order of LabVIEW's
// Change Mode menu (Add, Multiply, And, Or, Xor).
func TestCompoundMultiplyAndXorBuiltInLabVIEWAnswerAsLabVIEWDoes(t *testing.T) {
	for _, c := range []struct {
		file, fn string
		want     any
	}{{"CompoundMultiply.vi", "cpd_multiply", 12.0}, {"CompoundXor.vi", "cpd_xor", true}} {
		raw, err := os.ReadFile("../vi/testdata/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		in, err := vi.Read(raw, "x.vi")
		if err != nil {
			t.Fatal(err)
		}
		flows := in.Flows()
		found := false
		for _, n := range flows {
			if n["fn"] == c.fn {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: the compound node did not come across as %s", c.file, c.fn)
		}
		b, _ := json.Marshal(flows)
		parsed, err := engine.ParseFlows(b)
		if err != nil {
			t.Fatal(err)
		}
		m := NewManager(nil)
		t.Cleanup(m.Close)
		m.Apply(parsed)
		d, ok := m.Diagram("vi-x-bd")
		if !ok {
			t.Fatal("no diagram")
		}
		for _, p := range d.Problems {
			t.Fatalf("%s: %s", c.file, p)
		}
		r, err := m.Start("vi-x-bd", StartOptions{})
		if err != nil {
			t.Fatal(err)
		}
		<-r.Done()
		if st, err := r.State(); st != StateDone {
			t.Fatalf("%s: state %s, %v", c.file, st, err)
		}
		hit := false
		for k, v := range r.WireValues() {
			if strings.HasSuffix(k, ".value") && strings.Contains(k, ".out1>") {
				hit = true
				if v.Last != c.want {
					t.Errorf("%s: the indicator holds %v, LabVIEW shows %v", c.file, v.Last, c.want)
				}
			}
		}
		if !hit {
			t.Errorf("%s: nothing reached the indicator", c.file)
		}
	}
}

// A Bundle of the constants 3 and 4 into a cluster and an Unbundle that answers the cluster's second element to
// an indicator, built in LabVIEW 2026 Q3 on The Beast (internal/vi/testdata/ClusterBundle.vi). LabVIEW's
// indicator shows 4. It fails with the bundle and unbundle mapping off (the nodes stay LabVIEW nodes and the
// diagram stops) and with the element order reversed (it would show 3).
func TestClusterBundleUnbundleBuiltInLabVIEWAnswerAsLabVIEWDoes(t *testing.T) {
	raw, err := os.ReadFile("../vi/testdata/ClusterBundle.vi")
	if err != nil {
		t.Fatal(err)
	}
	in, err := vi.Read(raw, "x.vi")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[any]bool{}
	for _, n := range in.Flows() {
		seen[n["fn"]] = true
	}
	if !seen["bundle"] || !seen["unbundle"] {
		t.Fatalf("the bundle and the unbundle did not come across as functions: %v", seen)
	}
	b, _ := json.Marshal(in.Flows())
	parsed, err := engine.ParseFlows(b)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(nil)
	t.Cleanup(m.Close)
	m.Apply(parsed)
	d, ok := m.Diagram("vi-x-bd")
	if !ok {
		t.Fatal("no diagram")
	}
	for _, p := range d.Problems {
		t.Fatal(p)
	}
	r, err := m.Start("vi-x-bd", StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	<-r.Done()
	if st, err := r.State(); st != StateDone {
		t.Fatalf("state %s, %v", st, err)
	}
	hit := false
	for k, v := range r.WireValues() {
		if strings.HasSuffix(k, ".value") && strings.Contains(k, ".out2>") {
			hit = true
			if v.Last != 4.0 {
				t.Errorf("the indicator holds %v, LabVIEW shows 4", v.Last)
			}
		}
	}
	if !hit {
		t.Error("nothing reached the indicator")
	}
}
