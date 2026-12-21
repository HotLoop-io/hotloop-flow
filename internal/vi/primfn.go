package vi

// primFn says which FlowLab function runs a LabVIEW primitive, and where its terminals are.
// The terminal numbers are the primitive's own (parmIndex in the file); in lists the numbers
// of the terminals that are inputs, in the order the function takes them, and out the same
// for the outputs. Each entry is a function whose meaning NI's function reference gives
// and whose terminal numbers a real VI of the corpus agreed with.
type primFn struct {
	fn  string
	in  []int
	out []int
}

var primFns = map[int64]primFn{
	1050: {"add", []int{1, 2}, []int{0}},
	1051: {"subtract", []int{1, 2}, []int{0}},
	1052: {"multiply", []int{1, 2}, []int{0}},
	1053: {"divide", []int{1, 2}, []int{0}},
	1054: {"abs", []int{1}, []int{0}},
	1055: {"round", []int{1}, []int{0}},
	1057: {"increment", []int{1}, []int{0}},
	1058: {"decrement", []int{1}, []int{0}},
	1069: {"negate", []int{1}, []int{0}},
	1075: {"floor", []int{1}, []int{0}},
	1076: {"ceil", []int{1}, []int{0}},
	1141: {"to_int16", []int{1}, []int{0}},
	1142: {"to_int32", []int{1}, []int{0}},
	1144: {"to_uint16", []int{1}, []int{0}},

	1102: {"equal", []int{1, 2}, []int{0}},
	1105: {"not_equal", []int{1, 2}, []int{0}},
	1110: {"greater", []int{1, 2}, []int{0}},
	1103: {"greater_or_equal", []int{1, 2}, []int{0}},
	1111: {"less", []int{1, 2}, []int{0}},
	1104: {"less_or_equal", []int{1, 2}, []int{0}},
	1113: {"equal_zero", []int{1}, []int{0}},
	1114: {"greater_or_equal_zero", []int{1}, []int{0}},
	1118: {"less_zero", []int{1}, []int{0}},

	1061: {"and", []int{1, 2}, []int{0}},
	1062: {"or", []int{1, 2}, []int{0}},
	1064: {"not", []int{1}, []int{0}},
	1167: {"bool_to_01", []int{1}, []int{0}},
	1128: {"is_nan", []int{1}, []int{0}},
	1516: {"select", []int{1, 2, 3}, []int{0}},

	1809:  {"array_size", []int{1}, []int{0}},
	23063: {"empty_array", []int{1}, []int{0}},
	1112:  {"empty_string", []int{1}, []int{0}},
	1502:  {"string_length", []int{1}, []int{0}},
	1188:  {"upper", []int{1}, []int{0}},
	1900:  {"reverse_array", []int{1}, []int{0}},
	1120:  {"sort_array", []int{1}, []int{0}},
	1901:  {"search_array", []int{1, 2, 3}, []int{0}},
	1911:  {"and_elements", []int{1}, []int{0}},
	1910:  {"or_elements", []int{1}, []int{0}},
	1903:  {"add_elements", []int{1}, []int{0}},
	1904:  {"multiply_elements", []int{1}, []int{0}},
	1907:  {"array_max_min", []int{0}, []int{1, 2, 3, 4}},
	1127:  {"in_range_coerce", []int{2, 3, 4}, []int{0, 1}},
}

// PrimFnNames lists the FlowLab function names the table uses, for the test that every one runs.
func PrimFnNames() []string {
	seen := map[string]bool{}
	var out []string
	// the compound arithmetic modes are read from the node, not from a primitive number (cpdFn)
	for _, c := range append([]string{"cpd_add", "cpd_multiply", "cpd_and", "cpd_or", "cpd_xor", "bundle", "unbundle", "array_size_nd"}, LibVIFnNames()...) {
		seen[c] = true
		out = append(out, c)
	}
	for _, p := range primFns {
		if !seen[p.fn] {
			seen[p.fn] = true
			out = append(out, p.fn)
		}
	}
	return out
}
