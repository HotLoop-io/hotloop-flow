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
	raw, err := os.ReadFile("../vi/testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	in, err := vi.Read(raw, "x.vi")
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
	return out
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
