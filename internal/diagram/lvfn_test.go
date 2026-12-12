package diagram

import (
	"context"
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/HotLoop-io/hotloop-flow/internal/vi"
)

// Every function the importer can write is one the diagram runs.
func TestEveryImportedLabVIEWFunctionRuns(t *testing.T) {
	for _, n := range vi.PrimFnNames() {
		if _, ok := lvfns[n]; !ok {
			t.Errorf("the importer writes the LabVIEW function %q and the diagram has none", n)
		}
	}
	for n := range lvfns {
		found := false
		for _, m := range vi.PrimFnNames() {
			found = found || m == n
		}
		if !found {
			t.Errorf("the diagram runs %q and no primitive of the importer's table is it", n)
		}
	}
}

// What each function answers, from NI's function reference. Inputs are in the function's own
// terminal order (see internal/vi/primfn.go).
func TestLabVIEWFunctionsAnswerAsLabVIEWDoes(t *testing.T) {
	nan := math.NaN()
	cases := []struct {
		fn   string
		in   []any
		want []any
	}{
		// x is the second input, y the first: Subtract is x - y, Divide x / y
		{"subtract", []any{3.0, 10.0}, []any{7.0}},
		{"divide", []any{4.0, 10.0}, []any{2.5}},
		{"add", []any{3.0, 10.0}, []any{13.0}},
		{"multiply", []any{3.0, 10.0}, []any{30.0}},
		{"add", []any{[]any{1.0, 2.0}, 10.0}, []any{[]any{11.0, 12.0}}},
		{"increment", []any{4.0}, []any{5.0}},
		{"decrement", []any{4.0}, []any{3.0}},
		{"negate", []any{4.0}, []any{-4.0}},
		{"abs", []any{-4.5}, []any{4.5}},
		{"floor", []any{-1.5}, []any{-2.0}},
		{"ceil", []any{-1.5}, []any{-1.0}},
		// Round To Nearest sends a half to the even neighbor
		{"round", []any{2.5}, []any{2.0}},
		{"round", []any{3.5}, []any{4.0}},
		{"to_int32", []any{2.5e12}, []any{float64(math.MaxInt32)}},
		{"to_int16", []any{-1e9}, []any{float64(math.MinInt16)}},
		{"to_uint16", []any{-5.0}, []any{0.0}},
		{"equal", []any{3.0, 3.0}, []any{true}},
		{"not_equal", []any{3.0, 4.0}, []any{true}},
		{"greater", []any{3.0, 4.0}, []any{true}}, // x=4 > y=3
		{"less", []any{3.0, 4.0}, []any{false}},
		{"greater_or_equal", []any{4.0, 4.0}, []any{true}},
		{"less_or_equal", []any{4.0, 3.0}, []any{true}},
		{"equal", []any{"a", "a"}, []any{true}},
		{"equal_zero", []any{0.0}, []any{true}},
		{"greater_or_equal_zero", []any{-1.0}, []any{false}},
		{"less_zero", []any{-1.0}, []any{true}},
		{"and", []any{true, false}, []any{false}},
		{"or", []any{true, false}, []any{true}},
		{"not", []any{false}, []any{true}},
		{"bool_to_01", []any{true}, []any{1.0}},
		{"is_nan", []any{nan}, []any{true}},
		{"is_nan", []any{1.0}, []any{false}},
		// terminals f, s, t
		{"select", []any{"no", true, "yes"}, []any{"yes"}},
		{"select", []any{"no", false, "yes"}, []any{"no"}},
		{"array_size", []any{[]any{1.0, 2.0, 3.0}}, []any{3.0}},
		{"empty_array", []any{[]any{}}, []any{true}},
		{"empty_string", []any{""}, []any{true}},
		{"string_length", []any{"abcd"}, []any{4.0}},
		{"upper", []any{"abc"}, []any{"ABC"}},
		{"reverse_array", []any{[]any{1.0, 2.0, 3.0}}, []any{[]any{3.0, 2.0, 1.0}}},
		{"sort_array", []any{[]any{3.0, 1.0, 2.0}}, []any{[]any{1.0, 2.0, 3.0}}},
		// start index, element, array: the first match from the start index, or -1
		{"search_array", []any{0.0, 2.0, []any{1.0, 2.0, 2.0}}, []any{1.0}},
		{"search_array", []any{2.0, 2.0, []any{1.0, 2.0, 2.0}}, []any{2.0}},
		{"search_array", []any{0.0, 9.0, []any{1.0, 2.0}}, []any{-1.0}},
		{"and_elements", []any{[]any{true, false}}, []any{false}},
		{"or_elements", []any{[]any{true, false}}, []any{true}},
		{"add_elements", []any{[]any{1.0, 2.0, 3.0}}, []any{6.0}},
		{"multiply_elements", []any{[]any{2.0, 3.0, 4.0}}, []any{24.0}},
		{"array_max_min", []any{[]any{3.0, 9.0, 1.0}}, []any{9.0, 1.0, 1.0, 2.0}},
		// lower limit, x, upper limit: in range?, coerced x
		{"in_range_coerce", []any{0.0, 5.0, 3.0}, []any{false, 3.0}},
		{"in_range_coerce", []any{0.0, 2.0, 3.0}, []any{true, 2.0}},
		{"in_range_coerce", []any{0.0, -2.0, 3.0}, []any{false, 0.0}},
	}
	for _, c := range cases {
		got, err := lvfns[c.fn](c.in)
		if err != nil {
			t.Errorf("%s%v: %v", c.fn, c.in, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s%v = %v, want %v", c.fn, c.in, got, c.want)
		}
	}
}

// The node runs as a diagram node, through its ports.
func TestALabVIEWFunctionNodeRunsThroughItsPorts(t *testing.T) {
	k, ok := kinds["dia-lvfn"]
	if !ok {
		t.Fatal("no dia-lvfn kind")
	}
	op, err := k.New(map[string]any{"fn": "subtract", "inputs": "in1,in2", "outputs": "out1"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := op.Run(context.Background(), &Ctx{}, map[string]any{"in1": 3.0, "in2": 10.0})
	if err != nil || fmt.Sprint(out["out1"]) != "7" {
		t.Fatalf("got %v, %v", out, err)
	}
	if _, err := k.New(map[string]any{"fn": "nope"}); err == nil {
		t.Fatal("a function that is not there was accepted")
	}
	if _, err := lvfns["add"]([]any{"x", 1.0}); err == nil {
		t.Fatal("adding text was accepted")
	}
}

// A real VI of NI's icon editor: its Subtract node comes across as the subtract function with x, the
// upper terminal in LabVIEW, on the second input, so "Mouse Move Coords" minus "Mouse Down Coords".
func TestARealVIsSubtractKeepsItsTerminals(t *testing.T) {
	raw, err := os.ReadFile("../vi/testdata/CalculateAntsRect.vi")
	if err != nil {
		t.Fatal(err)
	}
	in, err := vi.Read(raw, "CalculateAntsRect.vi")
	if err != nil {
		t.Fatal(err)
	}
	flows := in.Flows()
	label := map[string]string{}
	var sub, add map[string]any
	for _, f := range flows {
		id, _ := f["id"].(string)
		if l, _ := f["label"].(string); l != "" {
			label[id] = l
		}
		if f["type"] == "dia-lvfn" {
			switch f["fn"] {
			case "subtract":
				sub = f
			case "add":
				add = f
			}
		}
	}
	if sub == nil || add == nil {
		t.Fatalf("the subtract and add nodes did not come across as functions: %v", flows)
	}
	from := map[string]string{} // input port -> the label of the node wired to it
	for _, f := range flows {
		ws, _ := f["wires"].([][]string)
		ews, _ := f["ew_in"].([][]string)
		for i := range ws {
			for j, to := range ws[i] {
				if to == sub["id"] {
					from[ews[i][j]] = fmt.Sprint(f["name"])
				}
			}
		}
	}
	if !strings.HasSuffix(from["in1"], "Mouse Down Coords") || !strings.HasSuffix(from["in2"], "Mouse Move Coords") {
		t.Errorf("the subtract node is fed %v, want in1 Mouse Down Coords and in2 Mouse Move Coords", from)
	}
}
