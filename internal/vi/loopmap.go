package vi

import "fmt"

// A LabVIEW for loop that FlowLab can run becomes a dia-for node: an array wired into an indexing input tunnel is
// the loop's items (the loop runs once for each element, so the count is the array's length), each shift register is
// a carried value (its left side starts from the wire on it, its right side is what the body hands on), a plain
// input tunnel is an input of the loop, an indexing output tunnel is the array the loop collects, a plain output
// tunnel is the value of the last pass, a concatenating output tunnel joins the arrays the body hands it ("concat"),
// a conditional output tunnel takes its pass only when the loop's condition terminal is true ("when"), and the
// iteration terminal is "iter", counted from 0 as in LabVIEW. What the mapping does not carry (a count wired together
// with an indexed input, a stop condition on a for loop, a two dimensional array, a count read inside the body, more
// than one conditional tunnel) leaves the loop as a LabVIEW node, so nothing runs on a guess.
type loopMapping struct {
	ports   []string // the node's input ports, aligned with ins
	ins     []int32
	outs    []int32 // terminal uids in FlowLab's output order: carried, results, collected, iterations, err
	carried []string
	start   map[string]any
	inNames []string
	outName []string
	ends    map[int32]bodyEnd
	while   bool
}

func loopMappable(n *Node, input func(Term) bool, wires []Wire) bool {
	_, ok := loopMap(n, input, wires)
	return ok
}

func zeroOf(code int) (any, bool) {
	switch {
	case code >= tdInt8 && code <= tdFloat64:
		return 0.0, true
	case code == tdBoolean:
		return false, true
	case code == tdString:
		return "", true
	case code == tdArray:
		return []any{}, true
	}
	return nil, false
}

func loopMap(n *Node, input func(Term) bool, wires []Wire) (*loopMapping, bool) {
	if (n.Class != "forLoop" && n.Class != "whileLoop") || len(n.Bodies) != 1 || len(n.Loop) == 0 {
		return nil, false
	}
	while := n.Class == "whileLoop"
	body := n.Bodies[0]
	src, dst := wireEnds(wires)
	bsrc, bdst := wireEnds(body.Wires)
	inner := map[int32]int32{} // data object uid -> the terminal inside the frame
	for _, bn := range body.Nodes {
		if bn.Class == "term" && len(bn.Terms) == 1 {
			inner[bn.Terms[0].DCO] = bn.Terms[0].UID
		}
	}
	byDCO := map[int32]LoopTerm{}
	for _, t := range n.Loop {
		byDCO[t.DCO] = t
	}
	lm := &loopMapping{ends: map[int32]bodyEnd{}, start: map[string]any{}, while: while}
	hasStop := false
	used := map[int32]bool{} // inner terminals handled
	var collectedOuter int32
	hasCollected, hasItems, hasN := false, false, false
	condTunnels, condTerms := 0, 0
	var condIn int32
	var nOuter int32
	var carriedOuts []int32
	var results []int32

	for _, t := range n.Loop {
		in := inner[t.DCO]
		wiredInside := in != 0 && (bsrc[in] || bdst[in])
		switch t.Kind {
		case "lMax":
			if wiredInside {
				return nil, false
			}
			if dst[t.Outer] {
				hasN, nOuter = true, t.Outer
			}
			used[in] = true
		case "lCnt":
			if wiredInside {
				if !bsrc[in] {
					return nil, false
				}
				lm.ends[in] = bodyEnd{name: "iter", in: true}
			}
			used[in] = true
		case "lTst":
			// the condition terminal of a while loop: its inner terminal takes the wire, and the flag on the
			// terminal says whether a true stops the loop (the default) or keeps it going
			if !while || in == 0 || !bdst[in] || hasStop {
				return nil, false
			}
			hasStop = true
			name := "continue"
			if t.Mode == 1 {
				name = "stop"
			}
			lm.ends[in] = bodyEnd{name: name, in: false}
			used[in] = true
		case "lpTunConditionDCO":
			// the condition terminal of a conditional tunnel: its inner terminal takes the wire, and it is the
			// loop's one condition, so more than one conditional tunnel is not mapped
			if in == 0 || !bdst[in] || dst[t.Outer] || src[t.Outer] {
				return nil, false
			}
			condTerms++
			condIn = in
			used[in] = true
		case "parForWorkers":
			if wiredInside || dst[t.Outer] || src[t.Outer] {
				return nil, false
			}
			used[in] = true
		case "lSR":
			rt, ok := byDCO[t.Pair]
			if !ok || rt.Kind != "rSR" {
				return nil, false
			}
			rin := inner[rt.DCO]
			if in == 0 || rin == 0 || !bdst[rin] {
				return nil, false
			}
			name := fmt.Sprintf("sr%d", len(lm.carried)+1)
			lm.carried = append(lm.carried, name)
			if dst[t.Outer] {
				lm.ports = append(lm.ports, name)
				lm.ins = append(lm.ins, t.Outer)
			} else {
				z, ok := zeroOf(rt.Type)
				if !ok {
					return nil, false
				}
				lm.start[name] = z
			}
			if bsrc[in] {
				lm.ends[in] = bodyEnd{name: name, in: true}
			}
			lm.ends[rin] = bodyEnd{name: name, in: false}
			carriedOuts = append(carriedOuts, rt.Outer)
			used[in], used[rin] = true, true
		case "rSR":
			// handled with its left side
		case "lpTun":
			switch {
			case dst[t.Outer] && !src[t.Outer]:
				// an input
				if t.HasMode && t.Mode == 1 && !while {
					if hasItems || in == 0 || !bsrc[in] && wiredInside {
						return nil, false
					}
					hasItems = true
					lm.ports = append(lm.ports, "items")
					lm.ins = append(lm.ins, t.Outer)
					if bsrc[in] {
						lm.ends[in] = bodyEnd{name: "item", in: true}
					}
				} else if !t.HasMode {
					name := fmt.Sprintf("in%d", len(lm.inNames)+1)
					lm.inNames = append(lm.inNames, name)
					lm.ports = append(lm.ports, name)
					lm.ins = append(lm.ins, t.Outer)
					if bsrc[in] {
						lm.ends[in] = bodyEnd{name: name, in: true}
					}
				} else {
					return nil, false
				}
				used[in] = true
			case src[t.Outer] && !dst[t.Outer]:
				if in == 0 || !bdst[in] {
					return nil, false
				}
				if t.HasMode && (t.Mode == 1 || t.Mode == 2) && !while {
					if hasCollected {
						return nil, false
					}
					hasCollected, collectedOuter = true, t.Outer
					name := "collect"
					if t.Mode == 2 {
						name = "concat" // a concatenating tunnel joins the arrays the body hands it
					}
					lm.ends[in] = bodyEnd{name: name, in: false}
					if t.Cond {
						condTunnels++
					}
				} else if !t.HasMode {
					name := fmt.Sprintf("out%d", len(lm.outName)+1)
					lm.outName = append(lm.outName, name)
					results = append(results, t.Outer)
					lm.ends[in] = bodyEnd{name: name, in: false}
				} else {
					return nil, false
				}
				used[in] = true
			default:
				if wiredInside || src[t.Outer] || dst[t.Outer] {
					return nil, false
				}
				used[in] = true
			}
		default:
			// a condition or anything else on the frame
			if wiredInside || dst[t.Outer] || src[t.Outer] {
				return nil, false
			}
			used[in] = true
		}
	}
	if while {
		if !hasStop || hasN || hasItems || hasCollected {
			return nil, false
		}
	} else {
		if hasN && hasItems {
			return nil, false
		}
		if !hasN && !hasItems {
			return nil, false
		}
	}
	if condTunnels != condTerms || condTunnels > 1 {
		return nil, false
	}
	if condTunnels == 1 {
		lm.ends[condIn] = bodyEnd{name: "when", in: false}
	}
	if hasN {
		lm.ports = append(lm.ports, "n")
		lm.ins = append(lm.ins, nOuter)
	}
	// the output ports in FlowLab's order: carried values, results, collected, iterations, err
	lm.outs = append(lm.outs, carriedOuts...)
	lm.outs = append(lm.outs, results...)
	slot := int32(-1000000 - 10*n.UID)
	if !while {
		if hasCollected {
			lm.outs = append(lm.outs, collectedOuter)
		} else {
			lm.outs = append(lm.outs, slot)
		}
	}
	lm.outs = append(lm.outs, slot-1, slot-2) // iterations, err
	return lm, true
}
