package vi

import "strings"

// A call of a VI that ships with LabVIEW (vi.lib) is a call of a VI whose file is not the one being
// imported, and whose behavior NI documents. libVIs is the ones FlowLab runs itself. The terminal
// numbers are the node's own (the position the file gives each terminal of the call, the connector
// pane order), in is the one number of each input in the order the function takes them and out the
// outputs in the order it answers them. A call with a wired terminal that is not in the table stays
// a LabVIEW node, so nothing is guessed.
type libVI struct {
	fn  string
	in  []int
	out []int
}

// Color to RGB.vi takes a color (a 32 bit number, 0x00RRGGBB) and answers its red, green and blue as
// numbers of 8 bits. The numbers of its three outputs come from Get Grayscale Value, a VI of NI's icon
// editor that weighs them by ITU-R BT.709 (0.2126, 0.7152, 0.0722, the weights of luma for red, green
// and blue) and whose wires carry terminal 2 to the 0.2126, 3 to the 0.7152 and 4 to the 0.0722. The
// connector's first output, terminal 1, is not read here, and a call that wires it stays a LabVIEW node.
var libVIs = map[string]libVI{
	"color to rgb.vi": {"color_to_rgb", []int{0}, []int{2, 3, 4}},
}

// LibVIFnNames lists the functions the table uses, for the test that every one runs.
func LibVIFnNames() []string {
	var out []string
	for _, l := range libVIs {
		out = append(out, l.fn)
	}
	return out
}

func libVIOf(n *Node) (libVI, bool) {
	l, ok := libVIs[strings.ToLower(strings.TrimSpace(n.Label))]
	return l, ok && n.Class == "iUse"
}

// libVIWires says every terminal of the call that has a wire is one the table knows.
func libVIWires(n *Node, l libVI, input func(Term) bool, wired func(Term) bool) bool {
	known := map[[2]int]bool{}
	for _, s := range l.in {
		known[[2]int{s, 1}] = true
	}
	for _, s := range l.out {
		known[[2]int{s, 0}] = true
	}
	for _, t := range n.Terms {
		d := 0
		if input(t) {
			d = 1
		}
		if !known[[2]int{t.Param, d}] && wired(t) {
			return false
		}
	}
	return true
}

func libTerm(n *Node, param int, in bool, input func(Term) bool, i int) int32 {
	for _, t := range n.Terms {
		if t.Param == param && input(t) == in {
			return t.UID
		}
	}
	return -(1000*(n.UID+1) + int32(i) + 1)
}
