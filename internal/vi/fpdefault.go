package vi

import (
	"bytes"
	"encoding/binary"
	"math"
)

// The value a front panel control starts with is kept on the control's own object in the front panel heap
// (tag 571, the same bytes a constant keeps under OF__ConstValue): a number or boolean as its flattened bytes,
// a string as a 4 byte length and the text, a one dimensional array as a 4 byte length and the flattened
// elements. The control's type number counts differently from the block diagram's (index+1 into the heap type
// map instead of index+shift), a difference checked in the tests by the label LabVIEW writes into each type
// descriptor (a control called Tolerance has the type descriptor named Tolerance).
const tagFPDefault = 571

// heapTypeFP is the type descriptor of a front panel object's type number.
func (t *typeTable) heapTypeFP(id int64) *tdesc {
	if t == nil || id < 1 {
		return nil
	}
	i := int(id) + 1
	if i < 0 || i >= len(t.top) || t.top[i] < 0 || t.top[i] >= len(t.flat) {
		return nil
	}
	return &t.flat[t.top[i]]
}

// flatDesc is a type descriptor by its place in the table, for the element of an array.
func (t *typeTable) flatDesc(i int) *tdesc {
	if t == nil || i < 0 || i >= len(t.flat) {
		return nil
	}
	return &t.flat[i]
}

var scalarSize = map[int]int{tdInt8: 1, tdUInt8: 1, tdInt16: 2, tdUInt16: 2, tdInt32: 4, tdUInt32: 4, tdFloat32: 4, tdInt64: 8, tdUInt64: 8, tdFloat64: 8, tdBoolean: 1}

// scalarOf reads one flattened number or boolean of the type code.
func scalarOf(code int, c []byte) (any, bool) {
	sz, ok := scalarSize[code]
	if !ok || len(c) < sz {
		return nil, false
	}
	var u uint64
	for _, x := range c[:sz] {
		u = u<<8 | uint64(x)
	}
	switch code {
	case tdInt8:
		return float64(int8(u)), true
	case tdInt16:
		return float64(int16(u)), true
	case tdInt32:
		return float64(int32(u)), true
	case tdInt64:
		return float64(int64(u)), true
	case tdUInt8, tdUInt16, tdUInt32, tdUInt64:
		return float64(u), true
	case tdFloat32:
		return float64(math.Float32frombits(uint32(u))), true
	case tdFloat64:
		return math.Float64frombits(u), true
	case tdBoolean:
		return u != 0, true
	}
	return nil, false
}

// defaultOf reads a control's starting value by its type. kind is "number", "bool", "string" or "array",
// elem the kind of an array's items. Anything else (a cluster, a two dimensional array) is not read.
func defaultOf(types *typeTable, td *tdesc, c []byte) (v any, kind, elem string, ok bool) {
	switch {
	case td == nil:
		return nil, "", "", false
	case td.code == tdString:
		if len(c) >= 4 && int(binary.BigEndian.Uint32(c)) == len(c)-4 {
			return string(c[4:]), "string", "", true
		}
	case td.code == tdBoolean:
		if s, ok := scalarOf(tdBoolean, c); ok {
			return s, "bool", "", true
		}
	case td.code == tdArray:
		// descriptor data: dimension count (2), one size per dimension (4 each), then the element's type number (2)
		d := td.data
		if len(d) < 2 || int(d[0])<<8|int(d[1]) != 1 || len(d) < 8 || len(c) < 4 {
			return nil, "", "", false
		}
		et := types.flatDesc(int(d[6])<<8 | int(d[7]))
		if et == nil {
			return nil, "", "", false
		}
		n := int(binary.BigEndian.Uint32(c))
		sz, known := scalarSize[et.code]
		if !known || n < 0 || len(c) != 4+n*sz {
			return nil, "", "", false
		}
		out := make([]any, 0, n)
		for i := 0; i < n; i++ {
			e, ok := scalarOf(et.code, c[4+i*sz:])
			if !ok {
				return nil, "", "", false
			}
			out = append(out, e)
		}
		ek := "number"
		if et.code == tdBoolean {
			ek = "bool"
		}
		return out, "array", ek, true
	default:
		if _, known := scalarSize[td.code]; known {
			if s, ok := scalarOf(td.code, c); ok {
				return s, "number", "", true
			}
		}
	}
	return nil, "", "", false
}

// zeroDefault is what a control holds when the file keeps no starting value for it: LabVIEW leaves the value out
// when it is the type's default. Get Grayscale Value's input color is black (0) in LabVIEW and has none stored,
// and Parallel For Loop Reduction's Sums Match is unlit with none stored.
func zeroDefault(td *tdesc) (v any, kind string, ok bool) {
	v, kind, _, ok = zeroDefaultElem(nil, td)
	return
}

// zeroDefaultElem is zeroDefault with the items of an array: a one dimensional array of numbers or booleans is empty.
func zeroDefaultElem(types *typeTable, td *tdesc) (v any, kind, elem string, ok bool) {
	if td != nil && td.code == tdArray && types != nil {
		d := td.data
		if len(d) >= 8 && int(d[0])<<8|int(d[1]) == 1 {
			if et := types.flatDesc(int(d[6])<<8 | int(d[7])); et != nil {
				if _, known := scalarSize[et.code]; known {
					e := "number"
					if et.code == tdBoolean {
						e = "bool"
					}
					return []any{}, "array", e, true
				}
			}
		}
		return nil, "", "", false
	}
	return zeroScalar(td)
}

func zeroScalar(td *tdesc) (v any, kind, elem string, ok bool) {
	if td == nil {
		return nil, "", "", false
	}
	switch {
	case td.code == tdBoolean:
		return false, "bool", "", true
	case td.code == tdString:
		return "", "string", "", true
	case td.code >= tdInt8 && td.code <= tdFloat64:
		return 0.0, "number", "", true
	}
	return nil, "", "", false
}

// fpType is the type descriptor of a front panel control. Which of two numberings a file's front panel types follow
// is not told by the file (the two differ by one place, and a file that saved a control array follows one, a
// plain control the other), so the descriptor chosen is the one that carries the control's own label, which
// LabVIEW writes into it. Neither carrying it, the type is not taken.
func (t *typeTable) fpType(id int64, label string) *tdesc {
	if label == "" {
		return nil
	}
	for _, td := range []*tdesc{t.heapType(id), t.heapTypeFP(id)} {
		if td != nil && bytes.Contains(td.data, []byte(label)) {
			return td
		}
	}
	return nil
}

// clusterValues reads a cluster constant's flattened bytes into the list of its elements: the cluster's type
// descriptor is a count and then, for each element, the place of its descriptor in the table (read from
// UnbundleByName.vi, built in LabVIEW 2026 Q3: 0002 0004 0005 for the elements a and b). Numbers,
// booleans and text are read, and a cluster inside a cluster; anything else leaves the constant as a LabVIEW
// node. It returns what is left of the bytes.
func (t *typeTable) clusterValues(td *tdesc, c []byte) ([]any, []byte, bool) {
	if td == nil || td.code != tdCluster || len(td.data) < 2 {
		return nil, nil, false
	}
	n := int(td.data[0])<<8 | int(td.data[1])
	if len(td.data) < 2+2*n {
		return nil, nil, false
	}
	out := make([]any, 0, n)
	for i := 0; i < n; i++ {
		e := t.flatDesc(int(td.data[2+2*i])<<8 | int(td.data[3+2*i]))
		if e == nil {
			return nil, nil, false
		}
		switch {
		case e.code == tdCluster:
			v, rest, ok := t.clusterValues(e, c)
			if !ok {
				return nil, nil, false
			}
			out, c = append(out, v), rest
		case e.code == tdString:
			if len(c) < 4 {
				return nil, nil, false
			}
			l := int(binary.BigEndian.Uint32(c))
			if l < 0 || len(c) < 4+l {
				return nil, nil, false
			}
			out, c = append(out, string(c[4:4+l])), c[4+l:]
		default:
			sz, ok := scalarSize[e.code]
			if !ok || len(c) < sz {
				return nil, nil, false
			}
			v, ok := scalarOf(e.code, c)
			if !ok {
				return nil, nil, false
			}
			out, c = append(out, v), c[sz:]
		}
	}
	return out, c, true
}
