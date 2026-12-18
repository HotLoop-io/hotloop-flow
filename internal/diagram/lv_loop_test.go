package diagram

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HotLoop-io/hotloop-flow/internal/engine"
	"github.com/HotLoop-io/hotloop-flow/internal/vi"
)

// The LabVIEW example VIs ship with LabVIEW (and are NI's, so they are not in this repository). Set
// HOTLOOP_LABVIEW_EXAMPLES to LabVIEW's examples folder to run these (labview-install.sh keeps one on The Beast).
func labviewExample(t *testing.T, rel string) []byte {
	t.Helper()
	dir := os.Getenv("HOTLOOP_LABVIEW_EXAMPLES")
	if dir == "" {
		t.Skip("HOTLOOP_LABVIEW_EXAMPLES is not set")
	}
	raw, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// A whole LabVIEW VI with a for loop, imported from its file and run. Parallel For Loop Reduction.vi sums a
// 10,000 element array twice: in a for loop whose array comes in through an indexing tunnel and whose running
// total is a shift register that starts from a constant, and with Add Array Elements. It then compares the two
// within a tolerance control (1E-8) and lights Sums Match. Run in LabVIEW 2026 Q3 on The Beast the indicator is
// green, and the front panel's array starts with 30.8357, 20.4874, 38.3014, 50.3701 and 40.2985, which is what
// the importer reads. Here the loop's total must be the sum of the array and the indicator must be true.
func TestAWholeRealVIWithAForLoopImportsAndRuns(t *testing.T) {
	raw := labviewExample(t, "Structures/Parallel For Loop/Parallel For Loop Reduction.vi")
	in, err := vi.Read(raw, "Reduction.vi")
	if err != nil {
		t.Fatal(err)
	}
	flows := in.Flows()
	var arr []any
	loops := 0
	for _, n := range flows {
		if n["type"] == "dia-for" {
			loops++
		}
		if n["label"] == "Array" && n["type"] == "dia-control" {
			if err := json.Unmarshal([]byte(n["default"].(string)), &arr); err != nil {
				t.Fatal(err)
			}
		}
		if n["label"] == "Tolerance" && n["default"] != "1e-08" {
			t.Errorf("tolerance default %v, want 1e-08 as LabVIEW shows (1E-8)", n["default"])
		}
	}
	if loops != 1 {
		t.Fatalf("%d for loops came across as loops that run, want 1", loops)
	}
	if len(arr) != 10000 {
		t.Fatalf("the array has %d elements, want 10000", len(arr))
	}
	for i, want := range []float64{30.8357, 20.4874, 38.3014, 50.3701, 40.2985} {
		if got := arr[i].(float64); math.Abs(got-want) > 5e-5 {
			t.Errorf("array[%d] = %v, LabVIEW shows %v", i, got, want)
		}
	}
	sum := 0.0
	for _, v := range arr {
		sum += v.(float64)
	}
	b, _ := json.Marshal(flows)
	parsed, err := engine.ParseFlows(b)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(nil)
	t.Cleanup(m.Close)
	m.Apply(parsed)
	d, ok := m.Diagram("vi-reduction-bd")
	if !ok {
		t.Fatal("no diagram")
	}
	for _, p := range d.Problems {
		t.Fatalf("a problem on a VI that should run whole: %s", p)
	}
	r, err := m.Start("vi-reduction-bd", StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	<-r.Done()
	if st, err := r.State(); st != StateDone {
		t.Fatalf("state %s, %v", st, err)
	}
	var match, loopSum any
	for k, v := range r.WireValues() {
		// the loop's result leaves its shift register port sr1; the wire into that port starts it
		if i := strings.Index(k, ".sr1>"); i >= 0 {
			loopSum = v.Last
		}
		if strings.HasSuffix(k, ".value") && v.Last == true {
			match = v.Last
		}
	}
	if match != true {
		t.Errorf("Sums Match is %v, LabVIEW shows it lit", match)
	}
	if got, _ := loopSum.(float64); math.Abs(got-sum) > 1e-6 {
		t.Errorf("the loop's total is %v, the array's sum is %v", loopSum, sum)
	}
}

// A VI Fireball built in LabVIEW 2026 Q3 for this test (internal/vi/testdata/ForLoopIndex.vi): a for loop that
// runs N = 5 times and sends the iteration terminal i out through an indexing tunnel to an array indicator.
// In LabVIEW on The Beast the indicator holds 0 at index 0 and 4 at index 4, so it is [0 1 2 3 4]. Imported
// from the file the loop is a for loop that runs and the indicator gets the same array.
func TestAForLoopVIBuiltInLabVIEWRunsAsItDoesThere(t *testing.T) {
	raw, err := os.ReadFile("../vi/testdata/ForLoopIndex.vi")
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
	var got any
	for k, v := range r.WireValues() {
		if strings.Contains(k, ".collected>") {
			got = v.Last
		}
	}
	g, _ := json.Marshal(got)
	if string(g) != "[0,1,2,3,4]" {
		t.Errorf("the array indicator holds %s, LabVIEW shows 0 at index 0 and 4 at index 4", g)
	}
}
