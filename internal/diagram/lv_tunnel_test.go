package diagram

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/HotLoop-io/hotloop-flow/internal/engine"
	"github.com/HotLoop-io/hotloop-flow/internal/vi"
)

// runLabVIEWFile imports a VI of internal/vi/testdata, runs its diagram to the end, and returns what each wire last held.
func runLabVIEWFile(t *testing.T, file string) map[string]any {
	t.Helper()
	wires, _ := runLabVIEWFileWithIndicators(t, file)
	return wires
}

// runLabVIEWFileWithIndicators is runLabVIEWFile that also says which node id each indicator label is.
func runLabVIEWFileWithIndicators(t *testing.T, file string, subs ...string) (map[string]any, map[string]string) {
	t.Helper()
	raw, err := os.ReadFile("../vi/testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, s := range subs {
		b, err := os.ReadFile("../vi/testdata/" + s)
		if err != nil {
			t.Fatal(err)
		}
		files[s] = b
	}
	in, err := vi.ReadWith(raw, "x.vi", files)
	if err != nil {
		t.Fatal(err)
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
		t.Fatalf("a problem on a VI that should run whole: %s", p)
	}
	r, err := m.Start("vi-x-bd", StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	<-r.Done()
	if st, err := r.State(); st != StateDone {
		t.Fatalf("state %s, %v", st, err)
	}
	out := map[string]any{}
	for k, v := range r.WireValues() {
		out[k] = v.Last
	}
	labels := map[string]string{}
	for _, n := range in.Flows() {
		if n["type"] == "dia-indicator" {
			labels[n["label"].(string)] = n["id"].(string)
		}
	}
	return out, labels
}

// what an indicator of the label last held
func indicatorNamed(t *testing.T, wires map[string]any, labels map[string]string, label string) any {
	t.Helper()
	id, ok := labels[label]
	if !ok {
		t.Fatalf("no indicator called %q in %v", label, labels)
	}
	for k, v := range wires {
		if strings.HasSuffix(k, ">"+id+".value") {
			return v
		}
	}
	t.Fatalf("nothing reached the indicator %q (%s) in %v", label, id, wires)
	return nil
}

// the value the wire into the diagram's only indicator last held
func indicatorValue(t *testing.T, wires map[string]any) any {
	t.Helper()
	var got any
	hit := 0
	for k, v := range wires {
		// a wire of the top diagram (not of a body) that ends on an indicator's value port
		if strings.HasPrefix(k, "vi-x-bd/") && strings.HasSuffix(k, ".value") {
			got = v
			hit++
		}
	}
	if hit != 1 {
		t.Fatalf("want one indicator wire, found %d in %v", hit, wires)
	}
	return got
}

// A for loop whose output tunnel is set to Conditional (internal/vi/testdata/ForLoopConditionalTunnel.vi, built in
// LabVIEW 2026 Q3 on The Beast): i counts 0 to 4, the condition is i > 2, and the tunnel collects i only on the
// passes where it is true, so the array is 3 and 4 and Add Array Elements gives 7, which is what LabVIEW's
// indicator shows. It fails with the condition left out of the mapping (all five would be added, 10).
func TestAConditionalTunnelBuiltInLabVIEWCollectsOnlyThePassesThatPass(t *testing.T) {
	got := indicatorValue(t, runLabVIEWFile(t, "ForLoopConditionalTunnel.vi"))
	if g, _ := got.(float64); g != 7 {
		t.Errorf("the indicator holds %v, LabVIEW shows 7", got)
	}
}

// A for loop inside a for loop whose outer output tunnel is set to Concatenating (ForLoopConcatTunnel.vi, built in
// LabVIEW 2026 Q3 on The Beast): the inner loop makes the array 0, 1 and the outer loop runs five times, joining
// them into ten elements; Add Array Elements gives 5, which LabVIEW shows. Collected as an array of arrays instead
// it would not add up.
func TestAConcatenatingTunnelBuiltInLabVIEWJoinsTheArrays(t *testing.T) {
	got := indicatorValue(t, runLabVIEWFile(t, "ForLoopConcatTunnel.vi"))
	if g, _ := got.(float64); g != 5 {
		t.Errorf("the indicator holds %v, LabVIEW shows 5", got)
	}
}

// A 5 by 2 array made by a for loop in a for loop, the outer output tunnel indexing it (ForLoop2DArray.vi, built in
// LabVIEW 2026 Q3 on The Beast). Add Array Elements adds every element of an array of any number of dimensions:
// LabVIEW's indicator "sum" shows 5 (five rows of 0 and 1). Array Size of a two dimensional array is an array
// of its sizes, here 5 and 2, and adding those gives 7, which "sum 2" shows.
func TestATwoDimensionalArrayBuiltInLabVIEWAddsAndSizesAsLabVIEWDoes(t *testing.T) {
	wires, labels := runLabVIEWFileWithIndicators(t, "ForLoop2DArray.vi")
	if g, _ := indicatorNamed(t, wires, labels, "sum").(float64); g != 5 {
		t.Errorf("sum holds %v, LabVIEW shows 5", indicatorNamed(t, wires, labels, "sum"))
	}
	if g, _ := indicatorNamed(t, wires, labels, "sum 2").(float64); g != 7 {
		t.Errorf("sum 2 holds %v, LabVIEW shows 7", indicatorNamed(t, wires, labels, "sum 2"))
	}
}

// Unbundle By Name over a cluster constant of the elements a (3) and b (4), built in LabVIEW 2026 Q3 on The Beast
// (internal/vi/testdata/UnbundleByName.vi picks b, UnbundleByNameA.vi picks a): the indicator shows 4 and 3. The
// element comes from the node's own tag, so it fails with the constant read in the wrong order or the pick ignored
// (both files would then say the same thing).
func TestUnbundleByNameBuiltInLabVIEWAnswersTheElementItNames(t *testing.T) {
	for _, c := range []struct {
		file string
		want float64
	}{{"UnbundleByName.vi", 4}, {"UnbundleByNameA.vi", 3}} {
		got := indicatorValue(t, runLabVIEWFile(t, c.file))
		if g, _ := got.(float64); g != c.want {
			t.Errorf("%s: the indicator holds %v, LabVIEW shows %v", c.file, got, c.want)
		}
	}
}

// A VI that calls another VI, both built in LabVIEW 2026 Q3 on The Beast: SubAdd.vi adds its controls x (4 in the
// call) and y (30) into the indicator x+y, wired to cells of the connector pane (x+y on 3, x on 10, y on 11), and
// CallSubAdd.vi calls it with those two constants. LabVIEW's indicator shows 34. Imported together the call runs
// the sub-VI's diagram as a sub-diagram. Imported alone the call stays a LabVIEW node and the diagram stops, which
// is what this test fails with when the call is not mapped.
func TestACallOfASubVIBuiltInLabVIEWRunsTheSubVIsDiagram(t *testing.T) {
	wires, labels := runLabVIEWFileWithIndicators(t, "CallSubAdd.vi", "SubAdd.vi")
	if g, _ := indicatorNamed(t, wires, labels, "x+y").(float64); g != 34 {
		t.Errorf("the indicator holds %v, LabVIEW shows 34", indicatorNamed(t, wires, labels, "x+y"))
	}
}
