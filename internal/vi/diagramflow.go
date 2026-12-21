package vi

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// A FlowLab diagram is a tab whose nodes are dia-* entries. What the VI's block
// diagram holds that FlowLab has a node for comes across as that node: constants,
// controls and indicators. Everything else comes across as a dia-lv node in the
// place it had, with its wires, so the structure is the VI's own and the diagram
// reports every such node as a problem until a person replaces it.

// lvNode is a node as it will be written.
type lvNode struct {
	id      string
	typ     string
	name    string
	extra   map[string]any
	ports   []string // port names of the inputs when they are not in1, in2 or value
	ins     []int32  // terminal uids of the input ports, in port order
	outs    []int32
	level   int
	outWire [][]string
	outIn   [][]string
}

// diagramTabs writes one diagram and the diagrams of its structures as tabs.
func (in *Info) diagramTabs(slugID string) ([]map[string]any, []string) {
	var out []map[string]any
	var unmapped []string
	counts := map[string]int{}
	var calls []string
	var prims = map[int64]int{}
	panelOther := map[string]bool{}
	tabN := 0
	depth := 0
	active := map[string]bool{}
	var emit func(d *Diagram, tabID, label string, body bool, ends map[int32]bodyEnd)
	emit = func(d *Diagram, tabID, label string, body bool, ends map[int32]bodyEnd) {
		meta := map[string]any{}
		if body {
			meta["role"] = "body"
		}
		out = append(out, map[string]any{"id": tabID, "type": "tab", "label": label, "disabled": false, "info": "", "ew_diagram": meta})
		var nodes []*lvNode
		byTerm := map[int32]*lvNode{}
		isOut := map[int32]bool{}
		// A terminal is an input when a wire of this diagram ends on it and an
		// output when one starts there, which settles the tunnels of a structure
		// (an input on one side and an output on the other). A terminal no wire
		// touches goes by the flag the file keeps on it.
		src, dst := map[int32]bool{}, map[int32]bool{}
		for _, w := range d.Wires {
			src[w.From.Term] = true
			for _, r := range w.To {
				dst[r.Term] = true
			}
		}
		isInput := func(t Term) bool {
			if dst[t.UID] && !src[t.UID] {
				return true
			}
			if src[t.UID] && !dst[t.UID] {
				return false
			}
			return t.Input
		}
		for _, n := range d.Nodes {
			if body && ends != nil && n.Class == "term" && len(n.Terms) == 1 && ends[n.Terms[0].UID].name == "" && !src[n.Terms[0].UID] && !dst[n.Terms[0].UID] {
				// a terminal of the loop's frame that nothing inside is wired to (the count, the worker count)
				continue
			}
			ln := &lvNode{id: fmt.Sprintf("%s-n%d", tabID, n.UID), extra: map[string]any{}}
			input := isInput
			switch {
			case len(n.Terms) == 1 && ends[n.Terms[0].UID].name != "":
				// the end of a case structure's body: where a value comes in or goes back out
				e := ends[n.Terms[0].UID]
				ln.name = e.name
				ln.extra["name"] = e.name
				if e.in {
					ln.typ = "dia-body-in"
					ln.outs = []int32{n.Terms[0].UID}
				} else {
					ln.typ = "dia-body-out"
					ln.ins = []int32{n.Terms[0].UID}
				}
			case n.Select != nil && caseMappable(n, input, d.Wires):
				ln.typ = "dia-case"
				ln.name = ""
				cm, _ := caseMap(n, input, d.Wires)
				ln.ports = cm.ports
				ln.ins, ln.outs = cm.ins, cm.outs
				var tabs []string
				var labels []string
				for i, b := range n.Bodies {
					tabN++
					id := fmt.Sprintf("%s-body%d", slugID, tabN)
					bl := fmt.Sprintf("%s case %d", label, i+1)
					emit(b, id, clip(bl), true, cm.ends[i])
					tabs = append(tabs, id)
					labels = append(labels, clip(bl))
				}
				cases := map[string]string{}
				for _, c := range cm.cases {
					cases[c.name] = tabs[c.body]
				}
				cj, _ := json.Marshal(cases)
				ln.extra["cases"] = string(cj)
				if n.Select.Default >= 0 {
					ln.extra["default"] = tabs[n.Select.Default]
				}
				ln.extra["ins"] = strings.Join(cm.inNames, ",")
				ln.extra["outs"] = strings.Join(cm.outNames, ",")
				ln.extra["bodies"] = strings.Join(labels, ", ")
			case n.Panel != "" && panelType(n) != "":
				ln.typ = panelType(n)
				ln.name = n.Label
				ln.extra["label"] = n.Label
				ln.extra["kind"] = panelKind(n)
				if n.PanelKind == "indArr" {
					ln.extra["elem"] = n.DefaultElem
				}
				if ln.typ == "dia-control" && n.Default != nil {
					switch v := n.Default.(type) {
					case string:
						ln.extra["default"] = v
					case []any, bool, float64:
						if f, ok := v.(float64); ok {
							ln.extra["default"] = strconv.FormatFloat(f, 'g', -1, 64)
						} else if bl, ok := v.(bool); ok {
							ln.extra["default"] = strconv.FormatBool(bl)
						} else {
							b, _ := json.Marshal(v)
							ln.extra["default"] = string(b)
						}
					}
				}
				ln.ins, ln.outs = portsOf(n, "value", input)
			case n.HasConst:
				ln.typ = "dia-const"
				b, _ := json.Marshal(n.Const)
				ln.extra["value"] = string(b)
				ln.name = ""
				_, ln.outs = portsOf(n, "value", input)
			case n.Class == "prim" && hasPrimFn(n.PrimResID) && primFnWires(n, input):
				pf := primFns[n.PrimResID]
				ln.typ = "dia-lvfn"
				ln.name = primNames[n.PrimResID]
				ln.extra["fn"] = pf.fn
				if pf.fn == "array_size" && arrayDims(n) > 1 {
					// the size of a two or more dimensional array is an array with the size of each dimension
					ln.extra["fn"] = "array_size_nd"
				}
				var ins, outs []string
				for i, slot := range pf.in {
					ln.ins = append(ln.ins, slotTerm(n, slot, true, input, i))
					ins = append(ins, fmt.Sprintf("in%d", i+1))
				}
				for i, slot := range pf.out {
					ln.outs = append(ln.outs, slotTerm(n, slot, false, input, i))
					outs = append(outs, fmt.Sprintf("out%d", i+1))
				}
				ln.extra["inputs"] = strings.Join(ins, ",")
				ln.extra["outputs"] = strings.Join(outs, ",")
			case (n.Class == "forLoop" || n.Class == "whileLoop") && loopMappable(n, input, d.Wires):
				lm, _ := loopMap(n, input, d.Wires)
				tabN++
				id := fmt.Sprintf("%s-body%d", slugID, tabN)
				bl := fmt.Sprintf("%s loop", label)
				emit(n.Bodies[0], id, clip(bl), true, lm.ends)
				ln.typ = "dia-for"
				if lm.while {
					ln.typ = "dia-while"
				}
				ln.name = ""
				ln.extra["body"] = id
				ln.extra["carried"] = strings.Join(lm.carried, ",")
				ln.extra["ins"] = strings.Join(lm.inNames, ",")
				ln.extra["outs"] = strings.Join(lm.outName, ",")
				if len(lm.start) > 0 {
					sj, _ := json.Marshal(lm.start)
					ln.extra["start"] = string(sj)
				}
				ln.ports = lm.ports
				ln.ins, ln.outs = lm.ins, lm.outs
			case n.Class == "iUse" && in.subCall(n, input, src, dst) != nil:
				// a call of a VI that came along: its diagram runs as a sub-diagram, its connector pane terminals are
				// the sub-diagram's ports, named p<N> after the terminal's place on the pane
				sc := in.subCall(n, input, src, dst)
				if depth > 8 || active[sc.key] {
					ln.typ, ln.name = "dia-lv", clip(strings.TrimSpace(n.Label))
					ln.extra["lvclass"] = "iUse"
					break
				}
				tabN++
				id := fmt.Sprintf("%s-sub%d", slugID, tabN)
				active[sc.key] = true
				depth++
				emit(sc.sub.Diagram, id, clip(strings.TrimSpace(n.Label)), true, sc.ends)
				depth--
				active[sc.key] = false
				ln.typ = "dia-sub"
				ln.name = ""
				ln.extra["body"] = id
				ln.extra["ins"] = strings.Join(sc.inNames, ",")
				ln.extra["outs"] = strings.Join(sc.outNames, ",")
				ln.ports = sc.inNames
				ln.ins, ln.outs = sc.ins, sc.outs
			case n.Class == "iUse" && libVIWiresOK(n, input, src, dst):
				l, _ := libVIOf(n)
				ln.typ = "dia-lvfn"
				ln.name = strings.TrimSpace(n.Label)
				ln.extra["fn"] = l.fn
				var ins, outs []string
				for i, slot := range l.in {
					ln.ins = append(ln.ins, libTerm(n, slot, true, input, i))
					ins = append(ins, fmt.Sprintf("in%d", i+1))
				}
				for i, slot := range l.out {
					ln.outs = append(ln.outs, libTerm(n, slot, false, input, i))
					outs = append(outs, fmt.Sprintf("out%d", i+1))
				}
				ln.extra["inputs"] = strings.Join(ins, ",")
				ln.extra["outputs"] = strings.Join(outs, ",")
			case (n.Class == "mux" || n.Class == "demux") && clusterWires(n, input, src, dst):
				// Bundle and Unbundle: a cluster is a list of its elements in the order of the node's terminals, which
				// LabVIEW's own VI (ClusterBundle.vi) fixes: the bundle's inputs run first to last and its one output is
				// the cluster; the unbundle's one input is the cluster and its outputs are the elements in order
				ln.typ = "dia-lvfn"
				var ins, outs []string
				if n.Class == "mux" {
					ln.name, ln.extra["fn"] = "Bundle", "bundle"
				} else {
					ln.name, ln.extra["fn"] = "Unbundle", "unbundle"
				}
				for _, t := range n.Terms {
					if input(t) {
						ln.ins = append(ln.ins, t.UID)
						ins = append(ins, fmt.Sprintf("in%d", len(ins)+1))
					} else if n.Class == "demux" || len(ln.outs) == 0 {
						ln.outs = append(ln.outs, t.UID)
						outs = append(outs, fmt.Sprintf("out%d", len(outs)+1))
					}
				}
				ln.extra["inputs"] = strings.Join(ins, ",")
				ln.extra["outputs"] = strings.Join(outs, ",")
			case n.Class == "nMux" && unbundleByName(n, input, src, dst):
				// Unbundle By Name: the cluster is the node's one input and each output answers the element its tag
				// 107 names. It is FlowLab's unbundle with the elements it does not use left unwired
				ln.typ = "dia-lvfn"
				ln.name, ln.extra["fn"] = "Unbundle By Name", "unbundle"
				top := 0
				for _, t := range n.Terms {
					if !input(t) {
						top = max(top, t.Elem+1)
					}
				}
				outs := make([]int32, top)
				for i := range outs {
					outs[i] = -(1000*(n.UID+1) + int32(i) + 1)
				}
				var ins, onames []string
				for _, t := range n.Terms {
					if input(t) {
						ln.ins = append(ln.ins, t.UID)
						ins = append(ins, fmt.Sprintf("in%d", len(ins)+1))
					} else {
						outs[t.Elem] = t.UID
					}
				}
				for i := range outs {
					onames = append(onames, fmt.Sprintf("out%d", i+1))
				}
				ln.outs = outs
				ln.extra["inputs"] = strings.Join(ins, ",")
				ln.extra["outputs"] = strings.Join(onames, ",")
			case n.Class == "cpdArith" && cpdFn(n, input) != "":
				ln.typ = "dia-lvfn"
				ln.name = "Compound Arithmetic"
				ln.extra["fn"] = cpdFn(n, input)
				var ins []string
				for _, t := range n.Terms {
					if input(t) {
						ln.ins = append(ln.ins, t.UID)
						ins = append(ins, fmt.Sprintf("in%d", len(ins)+1))
					} else {
						ln.outs = append(ln.outs, t.UID)
					}
				}
				ln.extra["inputs"] = strings.Join(ins, ",")
				ln.extra["outputs"] = "out1"
			default:
				ln.typ = "dia-lv"
				ln.name = lvName(n)
				ln.extra["lvclass"] = n.Class
				if n.Panel != "" {
					ln.extra["lvclass"] = "front panel " + n.PanelKind
					panelOther[n.PanelKind] = true
				}
				var ins, outs []string
				for _, t := range n.Terms {
					if dst[t.UID] && src[t.UID] {
						ln.ins = append(ln.ins, t.UID)
						ins = append(ins, fmt.Sprintf("in%d", len(ins)+1))
						ln.outs = append(ln.outs, t.UID)
						outs = append(outs, fmt.Sprintf("out%d", len(outs)+1))
					} else if isInput(t) {
						ln.ins = append(ln.ins, t.UID)
						ins = append(ins, fmt.Sprintf("in%d", len(ins)+1))
					} else {
						ln.outs = append(ln.outs, t.UID)
						outs = append(outs, fmt.Sprintf("out%d", len(outs)+1))
					}
				}
				ln.extra["inputs"] = strings.Join(ins, ",")
				ln.extra["outputs"] = strings.Join(outs, ",")
				switch {
				case n.Class == "iUse":
					calls = append(calls, strings.TrimSpace(n.Label))
				case n.Class == "prim":
					prims[n.PrimResID]++
					ln.extra["lvprim"] = fmt.Sprintf("primitive %d (resource %d)", n.PrimIndex, n.PrimResID)
					if nm := primNames[n.PrimResID]; nm != "" {
						ln.extra["lvprim"] = nm + " (resource " + fmt.Sprint(n.PrimResID) + ")"
					}
				default:
					counts[n.Class]++
				}
				if len(n.Bodies) > 0 {
					var labels []string
					for i, b := range n.Bodies {
						tabN++
						id := fmt.Sprintf("%s-body%d", slugID, tabN)
						bl := fmt.Sprintf("%s %s %d", label, strings.ToLower(n.Class), i+1)
						emit(b, id, clip(bl), true, nil)
						labels = append(labels, clip(bl))
					}
					ln.extra["bodies"] = strings.Join(labels, ", ")
				}
			}
			nodes = append(nodes, ln)
			for _, u := range ln.outs {
				isOut[u] = true
				byTerm[u] = ln
			}
			for _, u := range ln.ins {
				byTerm[u] = ln
			}
		}
		// Terminals the wires of this diagram end on that belong to something
		// outside it, such as the tunnels of the structure that holds this body.
		edge := func(u int32, out bool) *lvNode {
			if ln := byTerm[u]; ln != nil {
				return ln
			}
			ln := &lvNode{id: fmt.Sprintf("%s-t%d", tabID, u), typ: "dia-lv", name: "tunnel", extra: map[string]any{"lvclass": "boundary terminal"}}
			if out {
				ln.outs = []int32{u}
				ln.extra["inputs"], ln.extra["outputs"] = "", "out1"
			} else {
				ln.ins = []int32{u}
				ln.extra["inputs"], ln.extra["outputs"] = "in1", ""
			}
			nodes = append(nodes, ln)
			byTerm[u] = ln
			return ln
		}
		for _, w := range d.Wires {
			src := edge(w.From.Term, true)
			oi := indexOf(src.outs, w.From.Term)
			if oi < 0 {
				// a terminal of a node that is not an output of it: wire from the node's first output
				oi = 0
			}
			for len(src.outWire) <= oi {
				src.outWire = append(src.outWire, nil)
				src.outIn = append(src.outIn, nil)
			}
			for _, to := range w.To {
				dst := edge(to.Term, false)
				ii := indexOf(dst.ins, to.Term)
				if ii < 0 {
					ii = 0
				}
				src.outWire[oi] = append(src.outWire[oi], dst.id)
				src.outIn[oi] = append(src.outIn[oi], portName(dst, ii))
			}
		}
		levels(nodes)
		rows := map[int]int{}
		for _, ln := range nodes {
			n := map[string]any{"id": ln.id, "type": ln.typ, "z": tabID, "x": 120 + ln.level*220, "y": 80 + rows[ln.level]*90}
			rows[ln.level]++
			if ln.name != "" {
				n["name"] = ln.name
			}
			for k, v := range ln.extra {
				n[k] = v
			}
			nOut := len(ln.outs)
			if len(ln.outWire) > nOut {
				nOut = len(ln.outWire)
			}
			wires := make([][]string, nOut)
			ewin := make([][]string, nOut)
			for i := 0; i < nOut; i++ {
				wires[i], ewin[i] = []string{}, []string{}
				if i < len(ln.outWire) {
					wires[i], ewin[i] = append(wires[i], ln.outWire[i]...), append(ewin[i], ln.outIn[i]...)
				}
			}
			n["wires"], n["ew_in"] = wires, ewin
			out = append(out, n)
		}
	}
	emit(in.Diagram, slugID, clipLabel(strings.TrimSuffix(in.Name, ".vi"))+" diagram", false, nil)
	// What was not mapped, by kind, so the dialog says it in a few lines.
	if len(prims) > 0 {
		var ks []string
		total := 0
		var idx []int
		for k, c := range prims {
			total += c
			idx = append(idx, int(k))
		}
		sort.Ints(idx)
		for _, k := range idx {
			if nm := primNames[int64(k)]; nm != "" {
				ks = append(ks, nm)
			} else {
				ks = append(ks, fmt.Sprintf("primitive %d", k))
			}
		}
		unmapped = append(unmapped, fmt.Sprintf("%d primitive node(s) FlowLab does not run yet (%s): they are on the diagram with their wires and stop it until they are replaced", total, strings.Join(ks, ", ")))
	}
	if len(calls) > 0 {
		unmapped = append(unmapped, fmt.Sprintf("%d call(s) of other VIs (%s): each is on the diagram with its wires and stops it until it is replaced; the VI called is another file", len(calls), strings.Join(dedupe(calls), ", ")))
	}
	var cs []string
	for k, c := range counts {
		cs = append(cs, fmt.Sprintf("%d %s", c, k))
	}
	sort.Strings(cs)
	if len(cs) > 0 {
		unmapped = append(unmapped, "structures and other nodes kept as LabVIEW nodes with their wires, which stop the diagram until replaced: "+strings.Join(cs, ", "))
	}
	if len(panelOther) > 0 {
		var ks []string
		for k := range panelOther {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		unmapped = append(unmapped, "front panel objects of a kind FlowLab has no control for ("+strings.Join(ks, ", ")+"), kept as LabVIEW nodes")
	}
	return out, unmapped
}

func panelType(n *Node) string {
	switch n.PanelKind {
	case "indArr":
		// a one dimensional array of numbers or booleans whose values the file gave
		if n.DefaultKind != "array" {
			return ""
		}
		if n.Panel == "indicator" {
			return "dia-indicator"
		}
		return "dia-control"
	case "stdNum", "stdColorNum", "stdBool", "stdString":
		if n.Panel == "indicator" {
			return "dia-indicator"
		}
		return "dia-control"
	}
	return ""
}

func panelKind(n *Node) string {
	switch n.PanelKind {
	case "indArr":
		return "array"
	case "stdBool":
		return "bool"
	case "stdString":
		return "string"
	}
	return "number"
}

// portsOf gives the input and the output terminal uids of a node that has one
// port named name.
func portsOf(n *Node, name string, input func(Term) bool) (ins, outs []int32) {
	for _, t := range n.Terms {
		if input(t) {
			ins = append(ins, t.UID)
		} else {
			outs = append(outs, t.UID)
		}
	}
	return
}

// cpdFn is the FlowLab function a compound arithmetic node runs, or "". The mode is the low three bits of the
// first byte of the node's flags and follows the order of the modes in LabVIEW's Change Mode menu: 0 Add,
// 1 Multiply, 2 And, 3 Or, 4 Xor. Files saved by LabVIEW 20 set bit 3 as well (Add is 8, And 10, Or 11 in NI's
// icon editor, where each was confirmed on a real VI), and files saved by 2026 Q3 do not: a Multiply and an Xor
// built in LabVIEW 2026 Q3 on The Beast (CompoundMultiply.vi, CompoundXor.vi) read 1 and 4, which with the older
// files' 9 and 12 fixes the table. An inverted input (bit 0 of a terminal's flags makes Add subtract and the
// others invert it) is not read, and a node with one stays a LabVIEW node, as does a node with a terminal of
// any type but a plain number (Add and Multiply) or a boolean (And, Or and Xor).
func cpdFn(n *Node, input func(Term) bool) string {
	if !n.HasCpdMode {
		return ""
	}
	var fn string
	numeric := func(c int) bool { return c >= tdInt8 && c <= tdFloat64 }
	boolean := func(c int) bool { return c == tdBoolean }
	var okType func(int) bool
	switch n.CpdMode & 7 {
	case 0:
		fn, okType = "cpd_add", numeric
	case 1:
		fn, okType = "cpd_multiply", numeric
	case 2:
		fn, okType = "cpd_and", boolean
	case 3:
		fn, okType = "cpd_or", boolean
	case 4:
		fn, okType = "cpd_xor", boolean
	default:
		return ""
	}
	ins, outs := 0, 0
	for _, t := range n.Terms {
		if !okType(t.Type) {
			return ""
		}
		if input(t) {
			ins++
			if t.Flags&1 != 0 {
				return ""
			}
		} else {
			outs++
		}
	}
	if ins < 2 || outs != 1 {
		return ""
	}
	return fn
}

func libVIWiresOK(n *Node, input func(Term) bool, src, dst map[int32]bool) bool {
	l, ok := libVIOf(n)
	return ok && libVIWires(n, l, input, func(t Term) bool { return src[t.UID] || dst[t.UID] })
}

// arrayDims is how many dimensions the array a primitive works on has. The file types the node's terminals in an
// order that does not follow the function's own terminal numbers (ForLoop2DArray.vi, built in LabVIEW 2026 Q3, types
// Array Size's terminal 0 as the two dimensional array and terminal 1 as the number), so it is the most dimensions of
// any terminal of the node.
func arrayDims(n *Node) int {
	d := 0
	for _, t := range n.Terms {
		d = max(d, t.Dims)
	}
	return d
}

func hasPrimFn(id int64) bool { _, ok := primFns[id]; return ok }

// primFnWires says the node's terminals are the ones the table expects: every terminal it has is
// one of the function's own. A node with a terminal the table does not know stays a LabVIEW node
// so nothing is guessed.
func primFnWires(n *Node, input func(Term) bool) bool {
	pf := primFns[n.PrimResID]
	known := map[[2]int]bool{}
	for _, s := range pf.in {
		known[[2]int{s, 1}] = true
	}
	for _, s := range pf.out {
		known[[2]int{s, 0}] = true
	}
	for _, t := range n.Terms {
		d := 0
		if input(t) {
			d = 1
		}
		if !known[[2]int{t.ParmIndex, d}] {
			return false
		}
	}
	return true
}

// slotTerm is the uid of the node's terminal with the given terminal number and direction, or a
// number that matches no terminal when the node has none there (the port is then unwired).
func slotTerm(n *Node, slot int, in bool, input func(Term) bool, i int) int32 {
	for _, t := range n.Terms {
		if t.ParmIndex == slot && input(t) == in {
			return t.UID
		}
	}
	return -(1000*(n.UID+1) + int32(i) + 1)
}

func lvName(n *Node) string {
	switch n.Class {
	case "iUse":
		if n.Label != "" {
			return "calls " + strings.TrimSpace(n.Label)
		}
		return "call of a VI"
	case "prim":
		if nm := primNames[n.PrimResID]; nm != "" {
			return nm
		}
		return fmt.Sprintf("primitive %d", n.PrimIndex)
	}
	if n.Label != "" {
		return n.Class + " " + n.Label
	}
	return n.Class
}

func portName(n *lvNode, i int) string {
	if i < len(n.ports) {
		return n.ports[i]
	}
	if n.typ == "dia-lv" || n.typ == "dia-lvfn" {
		return fmt.Sprintf("in%d", i+1)
	}
	return "value"
}

func indexOf(s []int32, v int32) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

func dedupe(s []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range s {
		if x == "" {
			x = "(unnamed)"
		}
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

func clip(s string) string { return clipLabel(s) }

// levels sets each node's column: how many wires it is from a node that has no input.
func levels(nodes []*lvNode) {
	byID := map[string]*lvNode{}
	for _, ln := range nodes {
		byID[ln.id] = ln
	}
	for pass := 0; pass <= len(nodes); pass++ {
		changed := false
		for _, ln := range nodes {
			for _, outs := range ln.outWire {
				for _, id := range outs {
					if t := byID[id]; t != nil && t.level < ln.level+1 && ln.level < len(nodes) {
						t.level = ln.level + 1
						changed = true
					}
				}
			}
		}
		if !changed {
			break
		}
	}
}

// clusterWires says a Bundle or Unbundle node has the shape ClusterBundle.vi, built in LabVIEW 2026 Q3 on The
// Beast, has: a bundle's wired input terminals followed by its cluster output (its first terminal that is not an
// input, which LabVIEW lists twice with one DCO, the second a hidden pass-through), an unbundle with one input
// and its elements as outputs. Every input of a bundle must be wired, because an unwired element is a value
// LabVIEW fills with the type's default and that is not read here.
func clusterWires(n *Node, input func(Term) bool, src, dst map[int32]bool) bool {
	ins, outs := 0, 0
	for _, t := range n.Terms {
		if input(t) {
			ins++
			if n.Class == "mux" && !dst[t.UID] {
				return false
			}
		} else {
			outs++
		}
	}
	if n.Class == "mux" {
		return ins >= 1 && outs >= 1
	}
	return ins == 1 && outs >= 1
}

// unbundleByName says an Unbundle By Name node has the shape UnbundleByName.vi (built in LabVIEW 2026 Q3 on The Beast)
// has: one wired input, the cluster, and one or more outputs that each name a different element.
func unbundleByName(n *Node, input func(Term) bool, src, dst map[int32]bool) bool {
	ins := 0
	seen := map[int]bool{}
	for _, t := range n.Terms {
		if input(t) {
			ins++
			if !dst[t.UID] {
				return false
			}
			continue
		}
		if seen[t.Elem] {
			return false
		}
		seen[t.Elem] = true
	}
	return ins == 1 && len(seen) >= 1
}

// A call of a sub-VI that came with the VI. The sub-VI's front panel terminals that sit on its connector pane are its
// ports: a control is an input and an indicator an output, each named p<N> for its place N on the pane, and the
// call's terminals carry the same numbers (Term.Param). Every input the sub-VI has must be wired at the call, since a
// control left unwired would run from its own default, which is not read here, and every wired terminal of the call
// must be one of the sub-VI's ports in the same direction. Anything else leaves the call a LabVIEW node.
type subCall struct {
	key      string
	sub      *Info
	ends     map[int32]bodyEnd
	inNames  []string
	outNames []string
	ins      []int32
	outs     []int32
}

func (in *Info) subCall(n *Node, input func(Term) bool, src, dst map[int32]bool) *subCall {
	if in.subs == nil || n.Class != "iUse" {
		return nil
	}
	key := strings.ToLower(strings.TrimSpace(n.Label))
	sub, ok := in.subs[key]
	if !ok || sub.Diagram == nil {
		return nil
	}
	type port struct {
		uid   int32
		param int
		in    bool
	}
	var ports []port
	ends := map[int32]bodyEnd{}
	for _, fn := range sub.Diagram.Nodes {
		if fn.Class != "fPTerm" || len(fn.Terms) != 1 || !onPane(fn) {
			continue
		}
		in := fn.Panel == "control"
		ports = append(ports, port{fn.Terms[0].UID, fn.Terms[0].Param, in})
		ends[fn.Terms[0].UID] = bodyEnd{name: fmt.Sprintf("p%d", fn.Terms[0].Param), in: in}
	}
	if len(ports) == 0 {
		return nil
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i].param < ports[j].param })
	sc := &subCall{key: key, sub: sub, ends: ends}
	byParam := map[int]port{}
	for _, p := range ports {
		byParam[p.param] = p
	}
	callTerm := map[int]Term{}
	for _, t := range n.Terms {
		if !src[t.UID] && !dst[t.UID] {
			continue
		}
		p, ok := byParam[t.Param]
		if !ok || p.in != input(t) {
			return nil
		}
		callTerm[t.Param] = t
	}
	for _, p := range ports {
		t, wired := callTerm[p.param]
		name := fmt.Sprintf("p%d", p.param)
		if p.in {
			if !wired {
				return nil
			}
			sc.inNames, sc.ins = append(sc.inNames, name), append(sc.ins, t.UID)
		} else {
			uid := -(1000*(n.UID+1) + int32(p.param) + 1)
			if wired {
				uid = t.UID
			}
			sc.outNames, sc.outs = append(sc.outNames, name), append(sc.outs, uid)
		}
	}
	return sc
}

// onPane says a front panel terminal is on the connector pane: LabVIEW numbers those from 0 and leaves the others
// with no number.
func onPane(fn *Node) bool { return fn.Terms[0].HasParam }
