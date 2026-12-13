package vi

import (
	"fmt"
	"strconv"
)

// A LabVIEW case structure that FlowLab can run becomes a dia-case node. Its selector is the one
// terminal of kind caseSel; each tunnel on its frame becomes an input or a result by the way the
// wires run; each body becomes a diagram whose body-in nodes are the selector and the input tunnels
// and whose body-out nodes are the result tunnels. What the structure does not carry across is left
// as a LabVIEW node, as before, so that nothing runs on a guess.

// bodyEnd names a terminal inside a body: where a value comes in or goes back out.
type bodyEnd struct {
	name string
	in   bool
}

type caseName struct {
	name string
	body int
}

type caseMapping struct {
	ports             []string // the node's input ports, selector first
	ins, outs         []int32  // terminal uids on the frame, in port order
	inNames, outNames []string
	ends              []map[int32]bodyEnd // per body, by the body's own terminal
	cases             []caseName
}

// maxCaseValues bounds how many selector values one structure's ranges are written out as.
const maxCaseValues = 256

func caseMappable(n *Node, input func(Term) bool, wires []Wire) bool {
	_, ok := caseMap(n, input, wires)
	return ok
}

func wireEnds(ws []Wire) (src, dst map[int32]bool) {
	src, dst = map[int32]bool{}, map[int32]bool{}
	for _, w := range ws {
		src[w.From.Term] = true
		for _, r := range w.To {
			dst[r.Term] = true
		}
	}
	return
}

func caseMap(n *Node, input func(Term) bool, wires []Wire) (*caseMapping, bool) {
	s := n.Select
	nb := len(n.Bodies)
	if s == nil || nb == 0 || s.Strings != 0 || len(s.Ranges) == 0 || s.Default >= nb {
		return nil, false
	}
	src, dst := wireEnds(wires)
	cm := &caseMapping{ends: make([]map[int32]bodyEnd, nb)}
	for i := range cm.ends {
		cm.ends[i] = map[int32]bodyEnd{}
	}
	// the selector
	sel := int32(-1)
	for _, t := range n.Terms {
		if t.Kind == "caseSel" {
			if sel >= 0 {
				return nil, false
			}
			sel = t.UID
		}
	}
	if sel < 0 || !dst[sel] {
		return nil, false
	}
	cm.ports = []string{"selector"}
	cm.ins = []int32{sel}
	// the selector's own terminal inside each body
	for i, b := range n.Bodies {
		found := false
		for _, bn := range b.Nodes {
			if bn.Class == "term" && len(bn.Terms) == 1 && bn.Terms[0].Kind == "caseSel" {
				if found {
					return nil, false
				}
				cm.ends[i][bn.Terms[0].UID] = bodyEnd{name: "selector", in: true}
				found = true
			}
		}
		if !found {
			return nil, false
		}
	}
	// the tunnels
	own := map[int32]bool{}
	for _, t := range n.Terms {
		own[t.UID] = true
	}
	for _, tn := range s.Tunnels {
		if len(tn.Inner) != nb || !own[tn.Outer] {
			return nil, false
		}
		isIn, isOut := false, false
		switch {
		case dst[tn.Outer] && !src[tn.Outer]:
			isIn = true
		case src[tn.Outer] && !dst[tn.Outer]:
			isOut = true
		case !dst[tn.Outer] && !src[tn.Outer]:
			// nothing is wired outside: the wires inside say which way it runs
			for i, b := range n.Bodies {
				bs, bd := wireEnds(b.Wires)
				if bs[tn.Inner[i]] {
					isIn = true
				}
				if bd[tn.Inner[i]] {
					isOut = true
				}
			}
			if isIn == isOut {
				isIn, isOut = false, false
			}
		}
		switch {
		case isIn:
			name := fmt.Sprintf("in%d", len(cm.inNames)+1)
			cm.inNames = append(cm.inNames, name)
			cm.ports = append(cm.ports, name)
			cm.ins = append(cm.ins, tn.Outer)
			for i, u := range tn.Inner {
				cm.ends[i][u] = bodyEnd{name: name, in: true}
			}
		case isOut:
			name := fmt.Sprintf("out%d", len(cm.outNames)+1)
			cm.outNames = append(cm.outNames, name)
			cm.outs = append(cm.outs, tn.Outer)
			for i, u := range tn.Inner {
				// a body that leaves a result unwired gives the default value only when the tunnel
				// says so, and the file's flag for that is not read: that structure stays as it was
				if _, bd := wireEnds(n.Bodies[i].Wires); !bd[u] {
					return nil, false
				}
				cm.ends[i][u] = bodyEnd{name: name, in: false}
			}
		default:
			return nil, false
		}
	}
	// the cases: each range written out, a closed range value by value
	seen := map[int64]bool{}
	inBool := true
	for _, r := range s.Ranges {
		if r.Body < 0 || r.Body >= nb || r.End < r.Start {
			return nil, false
		}
		single := r.StartType == 0 && r.EndType == 0 && r.Start == r.End
		closed := r.StartType == 1 && r.EndType == 1
		if !single && !closed {
			return nil, false
		}
		if r.End-r.Start >= maxCaseValues {
			return nil, false
		}
		for v := r.Start; v <= r.End; v++ {
			if seen[v] {
				continue
			}
			seen[v] = true
			if len(cm.cases) >= maxCaseValues {
				return nil, false
			}
			cm.cases = append(cm.cases, caseName{name: strconv.FormatInt(v, 10), body: r.Body})
			if v != 0 && v != 1 {
				inBool = false
			}
		}
	}
	// a boolean selector reads as 0 and 1 in the file and as false and true in FlowLab
	if inBool {
		for _, c := range append([]caseName(nil), cm.cases...) {
			if c.name == "0" {
				cm.cases = append(cm.cases, caseName{name: "false", body: c.body})
			} else {
				cm.cases = append(cm.cases, caseName{name: "true", body: c.body})
			}
		}
	}
	return cm, true
}
