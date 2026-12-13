package vi

import "testing"

func findSelect(d *Diagram) *Node {
	for _, n := range d.Nodes {
		if n.Select != nil {
			return n
		}
		for _, b := range n.Bodies {
			if s := findSelect(b); s != nil {
				return s
			}
		}
	}
	return nil
}

// The selector table is what pylabview reads from the same file: AssessRectangle's case structure
// names the values 0, 2, 4 and 8 for its second body and has its first as the default, and two tunnels
// that each have one terminal per body and one on the frame.
func TestACaseStructuresSelectorTableIsRead(t *testing.T) {
	in, err := Read(load(t, "AssessRectangle.vi"), "AssessRectangle.vi")
	if err != nil || in.Diagram == nil {
		t.Fatalf("%v %s", err, in.Why)
	}
	n := findSelect(in.Diagram)
	if n == nil {
		t.Fatal("no case structure")
	}
	s := n.Select
	want := []SelRange{{0, 0, 0, 0, 1}, {2, 2, 0, 0, 1}, {4, 4, 0, 0, 1}, {8, 8, 0, 0, 1}}
	if len(s.Ranges) != len(want) {
		t.Fatalf("ranges %v", s.Ranges)
	}
	for i := range want {
		if s.Ranges[i] != want[i] {
			t.Errorf("range %d: %v, want %v", i, s.Ranges[i], want[i])
		}
	}
	if s.Default != 0 || s.Strings != 0 {
		t.Errorf("default %d, strings %d", s.Default, s.Strings)
	}
	if len(s.Tunnels) != 2 || len(n.Bodies) != 2 {
		t.Fatalf("%d tunnels, %d bodies", len(s.Tunnels), len(n.Bodies))
	}
	for _, tn := range s.Tunnels {
		if len(tn.Inner) != 2 {
			t.Errorf("tunnel %d has %d inner terminals, want one per body", tn.Outer, len(tn.Inner))
		}
	}
}

// Anything the table does not say plainly is left as a LabVIEW node: a structure that is not run
// is reported, one that ran on a guess would give numbers that look right.
func TestACaseStructureIsMappedOnlyWhenItsTableIsPlain(t *testing.T) {
	in, err := Read(load(t, "AssessRectangle.vi"), "AssessRectangle.vi")
	if err != nil || in.Diagram == nil {
		t.Fatalf("%v %s", err, in.Why)
	}
	n := findSelect(in.Diagram)
	wires := in.Diagram.Wires
	// the wires of the diagram that holds the structure decide which tunnels are inputs
	if !caseMappable(n, func(tm Term) bool { return false }, wires) {
		t.Fatal("AssessRectangle's case structure is not mapped")
	}
	orig := *n.Select
	for name, mut := range map[string]func(s *Select){
		"a string case":               func(s *Select) { s.Strings = 1 },
		"an open ended range":         func(s *Select) { s.Ranges[0].StartType = 3 },
		"a range that runs backward":  func(s *Select) { s.Ranges[0].Start, s.Ranges[0].End = 5, 1 },
		"a body that is not there":    func(s *Select) { s.Ranges[0].Body = 7 },
		"a default that is not there": func(s *Select) { s.Default = 9 },
		"a range of thousands":        func(s *Select) { s.Ranges[0].StartType, s.Ranges[0].EndType, s.Ranges[0].End = 1, 1, 5000 },
		"a tunnel missing a body":     func(s *Select) { s.Tunnels[0].Inner = s.Tunnels[0].Inner[:1] },
	} {
		cp := orig
		cp.Ranges = append([]SelRange(nil), orig.Ranges...)
		cp.Tunnels = append([]Tunnel(nil), orig.Tunnels...)
		mut(&cp)
		m := *n
		m.Select = &cp
		if caseMappable(&m, func(tm Term) bool { return false }, wires) {
			t.Errorf("%s: the structure was mapped", name)
		}
	}
}
