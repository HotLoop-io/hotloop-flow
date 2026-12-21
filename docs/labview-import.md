# Bringing a LabVIEW VI

You have LabVIEW programs, and FlowLab runs the same kind of test bench. Import
the VI and FlowLab opens it, tells you what is in it, and tells you what it could
not take, so you start your diagram from the VI's own names and not from a blank
page.

## Use it

In the editor, **Import**, choose the `.vi` file. The dialog shows what did not
come across, in a list, and nothing is added until you press **Import**. Through
the API it is `POST /flows/import-vi` with `{"name": "...", "data": "<the VI, base64>"}`,
and an agent has it as the `import_vi` tool. Reading a VI saves and deploys nothing.

## What comes across

* the VI's description (the text from its properties),
* the version of LabVIEW that saved it,
* the names on the front panel, in the order the file holds them,
* the block diagram, as a FlowLab diagram tab with the VI's own wires:
  * constants, with their values read by the type the file gives them,
  * each front panel terminal, named, as a control or an indicator (a control
    starts a wire and an indicator ends one) of kind number, boolean or text,
  * every other node in its place with its terminals and its wires: a call of
    another VI (named), a primitive (by its number), a compound arithmetic node,
    a loop or a case structure that FlowLab does not run yet,
  * a for loop as a for loop that runs: an array wired into an indexing input tunnel is the loop's items (so it runs
    once for each element), each shift register is a carried value that starts from the wire on its left side (or
    the type's zero when none is wired) and comes out as the value the body last handed on, a plain tunnel in is an
    input and a plain tunnel out is the value of the last pass, an indexing output tunnel is the array the loop
    collects, a concatenating output tunnel joins the arrays the body hands it, a conditional output tunnel takes
    a pass only when the loop's condition terminal is true (one conditional tunnel to a loop), and the iteration
    terminal counts from 0,
  * a while loop as a while loop that runs, its condition terminal read both ways (Stop if True ends the loop when
    the value is true, Continue if True keeps it going while the value is true), with shift registers and plain
    tunnels as for a for loop,
  * a case structure with number or boolean cases as a case structure that runs: the selector,
    the values each body answers to (a range such as 300 to 399 is written out value by value),
    the default body, each tunnel as an input or a result by the way its wires run, and each
    body as a diagram whose body in and body out nodes are the selector and the tunnels,
  * the diagram inside each structure, as a tab of its own, with the structure's
    tunnels where its wires end,
* the other readable text of the diagram: free labels and comments.

They arrive as flows, with a comment on the first that says all of this, so the
VI is never mistaken for a diagram that came in.

## What does not

Said in the dialog, every time:

* a primitive FlowLab does not run yet. LabVIEW numbers its primitives and the file holds the
  number, not the name. The ones whose name and terminals NI's function reference gives
  (add, subtract, multiply, divide, compare, and, or, not, select, array size, search, sort and
  the like, 43 of them) arrive as LabVIEW functions that run in FlowLab as they do in LabVIEW. Any other
  primitive arrives as a "LabVIEW node", named when its name is known and wired as it was, and a
  diagram that holds one does not run: the error list names the node until you replace it with the
  node that does the same. A diagram that ran with a guess in that place would give numbers that
  are wrong while they look right.
* a case structure that has string cases, a range with no end or no start, more than 256 values, or a
  body that leaves a result tunnel unwired (LabVIEW gives that result its default value only when the
  tunnel is set to, and that setting is not read). It arrives as a LabVIEW node with its wires, as
  before, and stops the diagram until you replace it. A boolean selector reads 0 and 1 in the file,
  and the structure answers to 0, 1, false and true. A selector that is an error cluster does not
  run: FlowLab's case structure takes a boolean, a number or a string,
* a compound arithmetic node with an inverted input, or a terminal that is not a plain number (Add, Multiply) or
  boolean (And, Or, Xor). The mode is the low three bits of a byte of the node's flags, in the order of LabVIEW's Change
  Mode menu: 0 Add, 1 Multiply, 2 And, 3 Or, 4 Xor (LabVIEW 20 also sets bit 3, so its Add is 8). Add, And and Or were
  confirmed on NI's icon editor VIs, and Multiply (12 from 3 and 4) and Xor (True and False) on VIs built in LabVIEW
  2026 Q3,
* the settings inside the other nodes,
* the front panel controls' ranges and number formats, and the kinds FlowLab has no control for (a control's
  starting value does come across, for numbers, booleans, text and one dimensional arrays of numbers or booleans),
* the front panel's layout, fonts and colors, the icon and the connector pane's
  pattern,
* the contents of a VI it calls that was not chosen with it. Choose the VI and the VIs it calls together in the
  Import dialog (or send them as `files` to `POST /flows/import-vi`): the VI that nothing else calls is imported and
  each call of a VI that came along runs that VI's diagram as a sub-diagram, its front panel terminals on the
  connector pane as the ports (a control is an input, an indicator an output). Every input of the sub-VI must be
  wired at the call, because a control left unwired would run from its own default, which is not read, and the call
  stays a LabVIEW node otherwise. Built in LabVIEW 2026 Q3: CallSubAdd.vi calling SubAdd.vi gives 34. The other
  exception is a VI that ships with LabVIEW and FlowLab runs itself: Color to RGB.vi (red, green and blue of a 32 bit color,
  its output terminals read from Get Grayscale Value, which weighs them by the BT.709 weights). Get Grayscale
  Value imports whole and runs: pure red answers 54, green 182, blue 18, white 255. Any other call stays a
  LabVIEW node and stops the diagram.

## How the diagram is read

The VI is a resource file whose front panel and block diagram are stored as a
compressed tree of tagged objects. The community project
[pylabview](https://github.com/mefistotelis/pylabview) (MIT) documents the layout
of that tree and the number of every tag and object class, and this reader is
written in Go from that description (NOTICE has the credit). The tree gives the
nodes of a diagram, the terminals of each, and its wires as lists of terminals.
A wire's first terminal is its source. Each constant's type comes from the VI's
type table, so a stored four byte constant reads as the single precision number
it is: Get Grayscale Value's three constants read 0.2126, 0.7152 and 0.0722, the
weights its own description names.

The reader was checked against real VIs: for each of the seven test VIs the number
of wires read equals the number of signal objects pylabview finds in the same
file, every wire has a source and ends on a terminal that a node owns, and the
loop and case structures give their bodies.

A file that is not a VI, or is cut short, is refused with the reason.

## Tested on

The VIs in `internal/vi/testdata` (seven of them) are from
[ni/labview-icon-editor](https://github.com/ni/labview-icon-editor) (MIT), saved by
LabVIEW 20.0. They are NI's, with their license beside them.

All 425 VIs of that repository are read as well. For each one the number of wires the reader gives equals the
number of signal objects pylabview finds in the VI's block diagram (`internal/vi/testdata/icon-editor-wires.tsv`
holds the 425 counts, made by running pylabview's `readRSRC -x` on each file and counting `class="signal"`),
every wire has a source and ends on a terminal a node owns, no file is refused and none stops the reader, and the
diagram each one imports as compiles in the diagram engine with no problem but the LabVIEW nodes it names. The
corpus is 25 MB, so it is not in this repository: `HOTLOOP_LABVIEW_CORPUS=<a checkout of ni/labview-icon-editor>
go test ./internal/diagram -run EveryVIOfNIs` runs it (4823 nodes and 5162 top level wires between them).
