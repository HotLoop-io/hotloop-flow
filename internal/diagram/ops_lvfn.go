package diagram

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/HotLoop-io/hotloop-flow/internal/node"
)

// A LabVIEW function is what the VI importer writes where the VI had a primitive whose
// meaning is published (NI's function reference, which names each function, its terminals
// and what it does). Its inputs are in1, in2 and so on, and its outputs out1, out2, in the
// order of the terminal numbers the function has in LabVIEW, lowest first. lvfnUse says
// which each one is.
func init() {
	register(Kind{
		Descriptor: node.Descriptor{
			Type: "dia-lvfn", Color: "#c9c3d9", Icon: "lv", PaletteLabel: "LabVIEW function", LabelProp: "name",
			InputPorts: []string{"@inputs"}, OutputPorts: []string{"@outputs"},
			Props: []node.Prop{
				prop("name", "Name", node.PropString, ""),
				prop("fn", "Function", node.PropString, ""),
				prop("inputs", "Inputs, comma separated", node.PropString, ""),
				prop("outputs", "Outputs, comma separated", node.PropString, ""),
			},
			Help: "A LabVIEW function that came in with a VI and runs here as it does in LabVIEW. Its inputs are numbered from the lowest terminal number of the function.",
		},
		New: func(raw map[string]any) (Op, error) {
			fn := strProp(raw, "fn", "")
			f, ok := lvfns[fn]
			if !ok {
				return nil, fmt.Errorf("%q is not a LabVIEW function FlowLab runs", fn)
			}
			nIn := len(splitList(strProp(raw, "inputs", "")))
			return opFunc(func(_ context.Context, _ *Ctx, in map[string]any) (map[string]any, error) {
				args := make([]any, nIn)
				for i := range args {
					args[i] = in[fmt.Sprintf("in%d", i+1)]
				}
				outs, err := f(args)
				if err != nil {
					return nil, &Fault{Code: CodeBadInput, Source: fn + ": " + err.Error()}
				}
				res := map[string]any{}
				for i, v := range outs {
					res[fmt.Sprintf("out%d", i+1)] = v
				}
				return res, nil
			}), nil
		},
	})
}

// LVFns is the names of the functions the diagram runs, for the importer's test.
func LVFns() []string {
	var out []string
	for k := range lvfns {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

type lvfn func(in []any) ([]any, error)

func lvArith(f func(x, y float64) float64) lvfn {
	// inputs by terminal number: y (1), x (2); the answer is f(x, y)
	return func(in []any) ([]any, error) {
		r, err := broadcast(in[1], in[0], f)
		return []any{r}, err
	}
}

func lvUnary(f func(x float64) float64) lvfn {
	return func(in []any) ([]any, error) {
		r, err := broadcast(in[0], nil, func(a, _ float64) float64 { return f(a) })
		return []any{r}, err
	}
}

func lvCompare(f func(x, y float64) bool) lvfn {
	// y is terminal 1, x is terminal 2
	return func(in []any) ([]any, error) {
		x, y := in[1], in[0]
		if xs, ok := x.(string); ok {
			ys, _ := y.(string)
			return []any{f(strCmp(xs, ys), 0)}, nil
		}
		if xb, ok := x.(bool); ok {
			yb, _ := y.(bool)
			return []any{f(boolNum(xb), boolNum(yb))}, nil
		}
		a, ok1 := num(x)
		b, ok2 := num(y)
		if !ok1 || !ok2 {
			return nil, fmt.Errorf("%v and %v cannot be compared", x, y)
		}
		return []any{f(a, b)}, nil
	}
}

func strCmp(a, b string) float64 {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func boolNum(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func lvVsZero(f func(x float64) bool) lvfn {
	return func(in []any) ([]any, error) {
		x, ok := num(in[0])
		if !ok {
			return nil, fmt.Errorf("%v is not a number", in[0])
		}
		return []any{f(x)}, nil
	}
}

func lvArr(v any) ([]any, error) {
	if v == nil {
		return nil, nil
	}
	a, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("%v is not an array", v)
	}
	return a, nil
}

// lvFlat is the elements of an array of any number of dimensions in order, an array of arrays read row by row, as
// LabVIEW's array functions that work on every element of an n dimensional array do.
func lvFlat(a []any) []any {
	var out []any
	for _, e := range a {
		if inner, ok := e.([]any); ok {
			out = append(out, lvFlat(inner)...)
		} else {
			out = append(out, e)
		}
	}
	return out
}

func lvReduce(f func(acc, x float64) float64, start float64) lvfn {
	return func(in []any) ([]any, error) {
		a, err := lvArr(in[0])
		if err != nil {
			return nil, err
		}
		acc := start
		for _, e := range lvFlat(a) {
			x, ok := num(e)
			if !ok {
				return nil, fmt.Errorf("%v is not a number", e)
			}
			acc = f(acc, x)
		}
		return []any{acc}, nil
	}
}

// roundHalfEven is what LabVIEW's Round To Nearest does: halves go to the even neighbor.
func roundHalfEven(x float64) float64 { return math.RoundToEven(x) }

// A compound arithmetic node takes as many inputs as it has wired; an input with no wire is left out,
// as LabVIEW leaves it out. Add sums numbers (arrays by element); And and Or take booleans.
func lvCompoundAdd(in []any) ([]any, error) {
	var acc any
	for _, v := range in {
		if v == nil {
			continue
		}
		if acc == nil {
			acc = v
			continue
		}
		r, err := broadcast(acc, v, func(a, b float64) float64 { return a + b })
		if err != nil {
			return nil, err
		}
		acc = r
	}
	if acc == nil {
		return nil, fmt.Errorf("no input is wired")
	}
	return []any{acc}, nil
}

func lvCompoundMultiply(in []any) ([]any, error) {
	var acc any
	for _, v := range in {
		if v == nil {
			continue
		}
		if acc == nil {
			acc = v
			continue
		}
		r, err := broadcast(acc, v, func(a, b float64) float64 { return a * b })
		if err != nil {
			return nil, err
		}
		acc = r
	}
	if acc == nil {
		return nil, fmt.Errorf("no input is wired")
	}
	return []any{acc}, nil
}

// Xor of several booleans is true when an odd number are true.
func lvCompoundXor(in []any) ([]any, error) {
	wired, acc := false, false
	for _, v := range in {
		if v == nil {
			continue
		}
		wired = true
		acc = acc != truthy(v)
	}
	if !wired {
		return nil, fmt.Errorf("no input is wired")
	}
	return []any{acc}, nil
}

func lvCompoundBool(and bool) lvfn {
	return func(in []any) ([]any, error) {
		wired, acc := false, and
		for _, v := range in {
			if v == nil {
				continue
			}
			wired = true
			if and {
				acc = acc && truthy(v)
			} else {
				acc = acc || truthy(v)
			}
		}
		if !wired {
			return nil, fmt.Errorf("no input is wired")
		}
		return []any{acc}, nil
	}
}

// Color to RGB.vi: a 32 bit color is 0x00RRGGBB and the VI answers the three bytes, red first.
func lvColorToRGB(in []any) ([]any, error) {
	c, ok := num(in[0])
	if !ok || c < 0 || c > math.MaxUint32 {
		return nil, fmt.Errorf("%v is not a color", in[0])
	}
	v := uint32(c)
	return []any{float64(v >> 16 & 0xff), float64(v >> 8 & 0xff), float64(v & 0xff)}, nil
}

// Bundle makes a cluster of its inputs in order, a list; Unbundle answers a cluster's elements in order.
func lvBundle(in []any) ([]any, error) {
	return []any{append([]any{}, in...)}, nil
}

func lvUnbundle(in []any) ([]any, error) {
	c, ok := in[0].([]any)
	if !ok {
		return nil, fmt.Errorf("%v is not a cluster", in[0])
	}
	return append([]any{}, c...), nil
}

var lvfns = map[string]lvfn{
	"bundle":       lvBundle,
	"unbundle":     lvUnbundle,
	"color_to_rgb": lvColorToRGB,
	"cpd_add":      lvCompoundAdd,
	"cpd_multiply": lvCompoundMultiply,
	"cpd_and":      lvCompoundBool(true),
	"cpd_xor":      lvCompoundXor,
	"cpd_or":       lvCompoundBool(false),
	"add":          lvArith(func(x, y float64) float64 { return x + y }),
	"subtract":     lvArith(func(x, y float64) float64 { return x - y }),
	"multiply":     lvArith(func(x, y float64) float64 { return x * y }),
	"divide":       lvArith(func(x, y float64) float64 { return x / y }),
	"increment":    lvUnary(func(x float64) float64 { return x + 1 }),
	"decrement":    lvUnary(func(x float64) float64 { return x - 1 }),
	"negate":       lvUnary(func(x float64) float64 { return -x }),
	"abs":          lvUnary(math.Abs),
	"floor":        lvUnary(math.Floor),
	"ceil":         lvUnary(math.Ceil),
	"round":        lvUnary(roundHalfEven),
	"to_int32":     lvUnary(func(x float64) float64 { return math.Max(math.MinInt32, math.Min(math.MaxInt32, roundHalfEven(x))) }),
	"to_int16":     lvUnary(func(x float64) float64 { return math.Max(math.MinInt16, math.Min(math.MaxInt16, roundHalfEven(x))) }),
	"to_uint16":    lvUnary(func(x float64) float64 { return math.Max(0, math.Min(math.MaxUint16, roundHalfEven(x))) }),

	"equal":                 lvCompare(func(x, y float64) bool { return x == y }),
	"not_equal":             lvCompare(func(x, y float64) bool { return x != y }),
	"greater":               lvCompare(func(x, y float64) bool { return x > y }),
	"greater_or_equal":      lvCompare(func(x, y float64) bool { return x >= y }),
	"less":                  lvCompare(func(x, y float64) bool { return x < y }),
	"less_or_equal":         lvCompare(func(x, y float64) bool { return x <= y }),
	"equal_zero":            lvVsZero(func(x float64) bool { return x == 0 }),
	"greater_or_equal_zero": lvVsZero(func(x float64) bool { return x >= 0 }),
	"less_zero":             lvVsZero(func(x float64) bool { return x < 0 }),

	"and":        func(in []any) ([]any, error) { return []any{truthy(in[0]) && truthy(in[1])}, nil },
	"or":         func(in []any) ([]any, error) { return []any{truthy(in[0]) || truthy(in[1])}, nil },
	"not":        func(in []any) ([]any, error) { return []any{!truthy(in[0])}, nil },
	"bool_to_01": func(in []any) ([]any, error) { return []any{boolNum(truthy(in[0]))}, nil },
	"is_nan": func(in []any) ([]any, error) {
		x, ok := num(in[0])
		return []any{!ok || math.IsNaN(x)}, nil
	},

	// terminals: f (1), s (2), t (3): the answer is t when s is true, else f
	"select": func(in []any) ([]any, error) {
		if truthy(in[1]) {
			return []any{in[2]}, nil
		}
		return []any{in[0]}, nil
	},

	"array_size": func(in []any) ([]any, error) {
		a, err := lvArr(in[0])
		return []any{float64(len(a))}, err
	},
	// the size of an array of two or more dimensions: an array of the size of each, rows first
	"array_size_nd": func(in []any) ([]any, error) {
		a, err := lvArr(in[0])
		if err != nil {
			return nil, err
		}
		dims := []any{float64(len(a))}
		for len(a) > 0 {
			inner, ok := a[0].([]any)
			if !ok {
				break
			}
			dims = append(dims, float64(len(inner)))
			a = inner
		}
		return []any{dims}, nil
	},
	"empty_array": func(in []any) ([]any, error) {
		a, err := lvArr(in[0])
		return []any{len(a) == 0}, err
	},
	"empty_string": func(in []any) ([]any, error) {
		s, _ := in[0].(string)
		return []any{s == ""}, nil
	},
	"string_length": func(in []any) ([]any, error) {
		s, _ := in[0].(string)
		return []any{float64(len(s))}, nil
	},
	"upper": func(in []any) ([]any, error) {
		s, _ := in[0].(string)
		return []any{strings.ToUpper(s)}, nil
	},
	"reverse_array": func(in []any) ([]any, error) {
		a, err := lvArr(in[0])
		out := make([]any, len(a))
		for i, e := range a {
			out[len(a)-1-i] = e
		}
		return []any{out}, err
	},
	"sort_array": func(in []any) ([]any, error) {
		a, err := lvArr(in[0])
		out := append([]any{}, a...)
		sort.SliceStable(out, func(i, j int) bool {
			if x, ok := num(out[i]); ok {
				y, _ := num(out[j])
				return x < y
			}
			xs, _ := out[i].(string)
			ys, _ := out[j].(string)
			return xs < ys
		})
		return []any{out}, err
	},
	// terminals: start index (1), element (2), array (3): the index of the first match from start, or -1
	"search_array": func(in []any) ([]any, error) {
		a, err := lvArr(in[2])
		if err != nil {
			return nil, err
		}
		start, _ := num(in[0])
		if start < 0 {
			start = 0
		}
		for i := int(start); i < len(a); i++ {
			if equalValues(a[i], in[1]) {
				return []any{float64(i)}, nil
			}
		}
		return []any{float64(-1)}, nil
	},
	"and_elements": func(in []any) ([]any, error) {
		a, err := lvArr(in[0])
		for _, e := range a {
			if !truthy(e) {
				return []any{false}, err
			}
		}
		return []any{true}, err
	},
	"or_elements": func(in []any) ([]any, error) {
		a, err := lvArr(in[0])
		for _, e := range a {
			if truthy(e) {
				return []any{true}, err
			}
		}
		return []any{false}, err
	},
	"add_elements":      lvReduce(func(a, x float64) float64 { return a + x }, 0),
	"multiply_elements": lvReduce(func(a, x float64) float64 { return a * x }, 1),
	// the array (1); out: max value, max index, min value, min index
	"array_max_min": func(in []any) ([]any, error) {
		a, err := lvArr(in[0])
		if err != nil || len(a) == 0 {
			return []any{float64(0), float64(-1), float64(0), float64(-1)}, err
		}
		mx, mn, mi, ni := math.Inf(-1), math.Inf(1), 0, 0
		for i, e := range a {
			x, ok := num(e)
			if !ok {
				return nil, fmt.Errorf("%v is not a number", e)
			}
			if x > mx {
				mx, mi = x, i
			}
			if x < mn {
				mn, ni = x, i
			}
		}
		return []any{mx, float64(mi), mn, float64(ni)}, nil
	},
	// lower limit (2), x (3), upper limit (4); out: in range?, coerced x. Terminal numbers start at 2, so inputs come in this order.
	"in_range_coerce": func(in []any) ([]any, error) {
		lo, ok1 := num(in[0])
		x, ok2 := num(in[1])
		hi, ok3 := num(in[2])
		if !ok1 || !ok2 || !ok3 {
			return nil, fmt.Errorf("limits and x have to be numbers")
		}
		c := math.Max(lo, math.Min(hi, x))
		return []any{x >= lo && x <= hi, c}, nil
	},
}

func equalValues(a, b any) bool {
	if x, ok := num(a); ok {
		y, ok2 := num(b)
		return ok2 && x == y
	}
	return fmt.Sprint(a) == fmt.Sprint(b)
}
