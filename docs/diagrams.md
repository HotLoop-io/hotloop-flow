# FlowLab: diagrams

Build a test bench or a data logger by drawing it, and watch every value move on the wire. FlowLab is the part of Flow for that job. A diagram is its unit, and it is the other way Flow runs a tab. In a flow, a message goes through a node
and any input wakes it. In a diagram, each node runs once per run, when every input
that has a wire holds a value. Two nodes with no wire between them run at the same
time. That is how you build a test bench or a data logger. You read a device, parse it, decide whether it is steady, show it and write it down.

Flows are untouched by any of this. A tab that carries `ew_diagram` is left out of the
message runtime, and every other tab runs exactly as before.

What that means for you: you draw the logic once, press Run, and watch the values
move on the wires. Anyone with the panel address can watch the same run on a phone.

## The file

A diagram is a tab with an `ew_diagram` object. Its nodes are ordinary entries of the
flow file. `wires` names the node a wire goes to, as always. `ew_in` on the source node says which input of that target each wire lands on, in the same shape:

```json
{ "id": "a", "type": "dia-const", "z": "d", "value": "1", "x": 100, "y": 80,
  "ew_in": [["a"], []], "wires": [["sum"], []] }
```

The file loads and saves byte for byte with these keys in it. Settings of the tab:

| Key | What it does |
|---|---|
| `autostart` | `true` starts the run when Flow starts and after every deploy, with no browser open. |
| `role` | `"body"` for a diagram that a loop runs. A body is not run by itself. |

Every node also has an optional `after` input and a `done` output. Wire one node's
`done` to another's `after` and the second waits for the first, with nothing else
between them. The order is a wire you can see and diff.

## Running

A diagram runs from what is deployed. In the editor, open a diagram tab and press Run.
The bar over the canvas has:

- **Highlight execution**: every node waits a moment before it runs so you can follow it. The wire a value crossed lights up, and it turns itself off after ten minutes.
- **Pause, Resume, Step into, Step over, Step out**: step goes node by node. Over runs
  a loop's whole body. Into stops at the first node in it.
- **Break on selected**: a breakpoint on the selected node. Double press a wire to probe it (it keeps its last 100 values) or to break when a value arrives.
  A probe never changes a run.
- **Open panel**: the operator's page.

Hover any wire after a run for the last value it carried. The problems button lists
every reason a diagram cannot run, each naming the node and the input.

The same things are an API for scripts and CI:

| Call | What it does |
|---|---|
| `GET /diagrams`, `GET /diagrams/{id}` | What is deployed, the panel, the last value on every wire. |
| `GET /diagrams/{id}/trace` | What the last run did, in order: every node that started or finished and every value that crossed a wire, with the milliseconds into the run. A diagram that has not run since it was deployed answers 404. |
| `POST /diagrams/{id}/run`, `/stop`, `/debug` | Needs `diagram.run`. Each is in the audit log with who. |
| `POST /diagrams/{id}/sub` | Send `{flows, nodes, name}` and get the flow file back with those nodes made into a sub-diagram. Reads and computes only; nothing is saved or deployed. |
| `PUT /diagrams/{id}/controls/{node}` | Set a control. Checked against its kind, range and choices. |
| `PUT /diagrams/{id}/breakpoints`, `/probes` | Keys are a node id, `wire:<wire key>` or `diagram:<tab>`. |

Events for a run use the editor's socket, as `diagram/<id>/node`,
`token`, `run`, `paused` and `values`.

## Nodes

| Node | What it does |
|---|---|
| `dia-const`, `dia-math`, `dia-compare`, `dia-logic` | Values and arithmetic. Math works one by one on arrays. |
| `dia-wait` | Waits, then passes its input on. |
| `dia-bundle`, `dia-field`, `dia-array` | Records and arrays. |
| `dia-while`, `dia-for` | Loops. The body is a diagram of its own, named by its tab. Carried values start from a wire or from Start values and come out as they were on the last pass. A for loop takes a count or an array. A while loop runs at least once. |
| `dia-case` | Case structure. The value on `selector` picks one body to run, and only that body runs. A boolean picks `true` or `false`, a number picks the case of that value however it is written, and a string or an enum picks the case of that name. Cases are a JSON object of case name to diagram, and a value no case names runs the default. With no default the node puts an error on its error wire, and deploy warns that there is no default (a boolean with both cases is exempt). Every body must send out each result under the same name, and a body that does not is a problem at deploy. `case` out says which case ran. |
| `dia-body-in`, `dia-body-out` | The two ends of a body. `iter` is the pass number. `stop` ends a while loop. A carried value's name sends it round. |
| `dia-serial-open`, `dia-serial-read`, `dia-serial-write` | A serial port. Reads end at a terminator or a byte count. |
| `dia-instr-open`, `dia-instr-query`, `dia-scpi-parse` | A test instrument by address. See Instruments below. |
| `dia-parse-reading`, `dia-stable` | Take a number and unit out of a line, and say whether the last few agree. |
| `dia-log-text` | Appends a record as a row of a text file, with a time column. |
| `dia-daq-read` | Reads samples from a data acquisition task on NI hardware, through NI's gRPC Device Server. See Data acquisition below. |
| `dia-mqtt-out` | Publishes its value through an MQTT server the flow file configures, the same connection the MQTT nodes use. Mark it durable and a message the broker misses is written to disk and sent, in order, when the broker is back, even across a restart. |
| `dia-postgres-out` | Writes a record as one row of a table in PostgreSQL or TimescaleDB, through the server the flow file configures, the same connection the postgres node uses. Mark it durable and a row the database misses is kept on disk and written, in order, when it is back. See A database that goes down below. |
| `dia-log-tdms` | Appends a record to a TDMS file, one channel per field. See below. |
| `dia-control`, `dia-indicator`, `dia-chart` | The panel. |
| `dia-stats` | The mean, RMS, smallest, largest and standard deviation of an array. The standard deviation divides by n minus one, so it needs two readings. |
| `dia-integral` | The area under an array by the trapezoid rule, as one number or as the running area at each sample. |
| `dia-derivative` | The slope at each sample of an array. |
| `dia-filter` | A lowpass, highpass, bandpass or bandstop Butterworth filter of order 1 to 10 with a cutoff in hertz. |

### Filters

The filter node is a Butterworth filter: flat where it passes, no ripple, and 3 dB
down at the cutoff. Its design starts from the analog filter and the bilinear transform. The cutoff is prewarped, so the 3 dB point lands on the frequency you typed. It runs as a chain of second-order sections, so a high order stays accurate. A bandpass or
bandstop of order n has 2n poles. The cutoff sits above zero and below half the sample rate. A design that cannot be built is listed in the problems before the run.
The sample rate is a property, or an input that wins over it. The filter keeps its memory from call to call inside a run, so an array a loop cuts into pieces comes out as if it had been filtered whole. Every new run starts from rest.

It is not a linear-phase filter, so it delays different frequencies by different amounts. It has no zero-phase mode that filters forward and back. Where the timing between two signals has to line up, or a waveform's shape has to survive, pick a different filter. Integral and derivative take the time between samples from a `dt` input in seconds or a `rate` input in hertz. The Samples per second property is the third source.

### Log to TDMS

`dia-log-tdms` writes the measurements a test bench takes to a TDMS file. Data acquisition and analysis tools open that format. Wire a record into `row`. Each field of the record is a channel in one group. A record of `pressure`, `ok` and `operator` makes three channels. A number is stored as a 64 bit float, true or false
as a bool, and anything else as text. A field that holds a list of numbers adds the
whole list, which is how a block of samples goes in. Settings:

| Setting | Meaning |
|---|---|
| `path` | The file. A file that is already there is appended to, so one run after another builds one file. |
| `group` | The group the channels go in. |
| `columns` | The fields to log, in order. Empty logs every field, by name. |
| `properties` | A JSON object of properties for the file, such as `{"title": "bench 4", "station": 4}`, written when the run starts. |
| `sync` | On by default: each row reaches the disk before the node finishes. |

Each row is one segment, written in one piece. If the power goes in the middle of one, the file shows where it was cut. A reader returns every row before it, and the next run repairs the end of the file and goes on. A field's type is set by the first
row of a run. A later row that doesn't fit goes to the error wire as a bad input, such as text in a number column. The file stays as it was. A missing number is
written as not-a-number.

To open the file, use any TDMS reader. The library behind the node, `internal/tdms`,
also writes an optional `.tdms_index` beside the file, and reads files without one.
The library supports channel properties such as `unit_string` and the waveform properties `wf_start_time`, `wf_increment` and `wf_samples`. The node leaves them unset.

The reader accepts:

- little and big endian segments
- interleaved and contiguous data
- meta data left out of a segment when it hasn't changed, and a new object list
- 8, 16, 32 and 64 bit integers, 32 and 64 bit floats, bools, text and timestamps

It refuses these by name, without half reading the file:

- raw data written by a data acquisition driver
- scaled or compressed data
- extended precision floats
- fixed point and complex numbers

The writer writes little endian, contiguous data, and those same types.

### The error wire

Nodes that talk to the world have `err` in and `err` out. An error is a record: a
flag, a numeric code, the source text, and the node it came from. A node with an error coming in does no work and hands the error on. One fault at the start of a chain therefore skips everything after it and shows up once at the end. Wire an error to a loop's `err` body out and the loop stops on it, with the error on the loop's error out. An error indicator on the panel goes red on a fault and clears when the next
value arrives with none.

### A target that goes down

A durable `dia-mqtt-out` sends straight to the broker while it answers. When the broker goes quiet, Flow commits the message to its durable store before the node finishes. A pump then delivers the queue, oldest first, when the link is back. Anything put in while others wait goes behind them, so nothing overtakes. Delivery from the queue is at least once. A message whose send timed out because the client had not noticed the link was gone can still arrive when the client reconnects, so it can arrive twice. The queue lives in the same store and under the same disk quota as a durable wire. It drains after a restart with no run and no browser. Without durable, a message the broker misses is an error on the error wire.

### A database that goes down

`dia-postgres-out` writes each record it is given as one row, into the table you name through a `hotloop-flow-postgres` server. A record's fields go into the columns of the same name, so a record with `n` and `sensor` fills those two columns. List the columns, comma separated, to write only some of them or to fix their order. Leave the list empty and the node uses the record's fields. The node runs once for each pass of a loop, so a loop writes one row per pass. A table or a column that is not a plain name is a problem at deploy, so no stray statement reaches a run. A whole number goes into an integer, float or numeric column alike. A record or an array goes in as it is, which is what a json or jsonb column takes.

Name a **time column** and every row gets the time it arrived at the node. That is the time the reading was made, not the time it was written. A row that waited on disk for five minutes still carries the minute it was made.

Without **Keep what the database misses**, a row the database does not take is an error on the node's error wire and is gone. With it, the row goes straight in while the database answers. When the database goes quiet, Flow commits the row to its durable store before the node finishes, and the node's `sent` output says `false`. The rows wait on disk and survive a restart. They are written in order once the database is back, and nothing put in later overtakes them. A backlog is written many rows to a statement, up to 256. A backlog that built up while the database was away therefore catches up in seconds instead of at one round trip per row. The test leaves 30,000 rows waiting on disk, the size of five minutes at 100 a second. All of them are written in order within seconds of the database coming back.

Delivery from disk is at least once. A row whose insert was sent when the link died can have been committed with the answer lost. It is sent again, so it can be written twice, a batch at most. To keep one copy, give the table a unique key and choose **Skip** for On conflict, and the database drops the second one.

A row the database refuses for what is in it, such as a value too big for its column or a key already there with On conflict left at Error, would be refused every time. Flow lets it go with an audit event, `diagram.row_rejected`, that carries the row, and writes the rows behind it. One bad row therefore never stops the log. A database that is down, a table that is not there yet and a wrong password are different: those rows wait.

### Instruments

`dia-instr-open` takes an address. Use `10.0.0.5:5025` for a LAN instrument on a raw socket,
`serial:///dev/ttyUSB0?baud=19200&data=8&parity=E&stop=1` for a serial one, or a bare
`/dev/ttyUSB0` or `COM3` for 9600 8N1. The run closes the session when it ends. If the
link drops, the next query opens it again and the drop is counted on the session.

`dia-instr-query` writes a command and the terminator, then reads the reply. Pick text (a line, out of `reply`), none (a plain write), or block. Block reads a `#41024...` binary block and puts the samples out of `samples` as an array, as int8, uint8, int16, uint16, int32, float32 or float64, big or little endian. An indefinite `#0` block ends
at the first line end. A reply that does not come in time is a timeout on the error
wire naming the address.

`dia-scpi-parse` reads a text reply as a list of numbers, one number, an identity or a status byte. An identity (`*IDN?`) becomes manufacturer, model, serial and firmware. A status byte (`*STB?` or `*ESR?`) becomes the names of its set bits. The parsers are pure functions in
`internal/diagram/scpi` with tests.

### Serial

A port that goes away, like a pulled cable or an unplugged adapter, is a fault on the read's error wire. The next read tries to open it again, once a second, and counts
the loss and the return. On Linux, a port has flow control of none, hardware (RTS and CTS) or software (XON and XOFF), set on the terminal itself. A pseudo terminal shows the setting arrive.

### Data acquisition

`dia-daq-read` reads a task from NI hardware, such as a CompactDAQ chassis, through
NI's own open gRPC Device Server. Flow talks to that server over the network, so the hardware can sit on a different machine. Flow needs no NI driver and no vendor library of its own, and it stays one static binary.

**On the machine the hardware is attached to**, install NI's DAQmx driver and NI's
gRPC Device Server (https://github.com/ni/grpc-device, MIT licensed). The server
listens on that machine only (`localhost`, port 31763) until its configuration file
says otherwise. To reach it from Flow on another machine, set `address` in its `server_config.json` to `[::]` or the interface you want. Turn on TLS by setting `server_cert` and `server_key`, plus `root_cert` for mutual TLS, with the files in the `certs` folder beside the configuration. NI's README has the details for the version
you run. Close the server's default, unsecured port on a plant network, because anyone who can reach it can run the hardware.

**In the node**, set:

* `address` to `host:port` of the server.
* `tls` to one of three values:
  * `off`, only for a server on the same machine.
  * `on`, where Flow checks the server's certificate against `caFile`, or the
    system's authorities if that is empty.
  * `mutual`, where Flow also presents `certFile` and `keyFile`, which the server
    checks against its `root_cert`.
* `serverName` is the name to look for in the server's certificate when it is not
  the host in `address`.
* `device` and `channels` to name the hardware, such as `cDAQ1Mod1` and `ai0:3`, or a
  list like `ai0, ai2`. `kind` is `voltage`, `current`, or `thermocouple`, with `min`
  and `max` for the range you expect and `terminal` for the wiring. Thermocouples take
  a `tcType` and a `unit` and use the module's own cold junction compensation.
* `mode`, `rate`, and `samples`. Finite mode takes one acquisition of `samples` per
  channel at `rate` on every call, starting it again each time. Continuous mode starts the task on the first call. Each call then reads the next `samples`, so a node in a loop body reads a stream block by block. `trigger` starts the task on a digital edge
  at a terminal such as `/cDAQ1/PFI0`.

`y` is an array of samples for one channel, or an array of arrays, one per channel in the order named. `dt` is the seconds between samples, one over the rate. A block's length in seconds is its sample count times `dt`, so 1,000 samples at 1,000 samples a second cover 1.000 s. The device's own clock times the samples, as it always
does. Flow only moves the data. A refusal from the server or the driver comes out on `err` with the driver's own code and text. A server that does not answer in `callTimeoutSec` is a timeout. The task lives for the run, and the server clears it when the run ends, so the hardware is free again.

Supported: analog voltage in, analog current in, and thermocouple temperature in, finite or continuous, with a sample clock and an optional digital start trigger. Not yet built: digital in and out and counters, which use different read calls, plus writes, other trigger types and scaling beyond what the module does.

**This has not been run against NI's server.** There is no NI hardware, driver, or
server in our lab. Every test runs against a stand-in server we wrote, which speaks
the same calls and answers with a sine wave. What backs the wire format is a test that
reads NI's own protocol files, kept in `third_party/ni-grpc-device/`, and checks that
every message the client sends and reads has the same field numbers, names, and types.
That shows we say the right words. It does not show NI's server behaves the way the
stand-in does.

## The panel

`/panel/<diagram id>` on a runtime opens a page of the diagram's controls, indicators and charts. It signs in the same way as the editor. It is built to be used
with a thumb: nothing on it is smaller than a finger. A chart keeps its last 1,024
points unless you change it, and says how many it has let go of. A graph replaces its
data with each array. An XY chart plots x against y and keeps history too. An intensity chart takes a grid: an array of rows of numbers that are all the same length, up to 512 by 512. It draws each value as a color from the smallest to the largest in it, and each new grid replaces the picture. A flat array or a ragged grid is an error on the node's error wire.

Several people can watch one run. Setting a control from the browser needs
`diagram.run`, is checked on the server, and is written to the audit log.

## Controls

A `dia-control` has a **kind** (what it holds) and a **look** (how the panel draws it).
The server checks every value against the kind, whatever the look is. A script that calls `PUT /diagrams/{id}/controls/{node}` is therefore held to the same rules as a finger.
What an operator sets is on the panel as soon as the diagram is deployed, before the first run. The control node hands the diagram that value each time it runs.

| Kind | Looks | What the diagram reads |
|---|---|---|
| `number` | `entry` (typed), `spin` (typed, with a minus and a plus button that step by `step` and stop at the range), `slider`, `knob` | a number, held to `min` and `max` when they are set |
| `bool` | `switch`, `button` (a press sets it true, and `latch` puts it back when the diagram reads it), `led` (an LED you press) | true or false |
| `string` | a text box | text |
| `enum` | a dropdown of `options` | one of the options |
| `array` | a list the operator adds items to and removes items from | a list of numbers, switches or text, by `elem`; `min` and `max` hold each number item, and `maxlen` holds the length |
| `record` | one input per field | an object with exactly the `fields` (`rate:number, on:bool, note:string`), every field always present |

A slider and a knob need a smallest and a largest value. A knob without both is a
warning at deploy and is drawn as a typed entry until it has them (a slider already
did the same). The knob is a dial that sweeps 270 degrees: drag round it with a mouse
or a finger, press on it to put it there, or use the arrow keys (one `step`), Page Up
and Page Down (ten steps), Home and End. It writes when you let go. The starting
value of an array is JSON (`[1, 2, 3]`) or a plain comma list (`1, 2, 3`), and the
starting value of a record is a JSON object (`{"rate": 3}`); a field that is left out
starts empty. A record with no fields, an unknown field name, or a starting value that
does not fit is a problem at deploy.

Every button, input, switch and dial on the panel is at least 44 pixels in both
directions, and the page does not scroll sideways on a 390 pixel phone.

A control is written when it is changed, and the diagram reads it when the control
node runs; there is no control that starts a run or fires a node by itself when it
changes. That is the event structure, and it is not built.

## What this is not

A diagram runs in a Go process on a general purpose operating system. Garbage
collection and the scheduler can delay a node by milliseconds, so a node can't promise
a deadline. Work that has to meet one belongs in a PLC or a runtime built for it. The
timing of samples from a data acquisition device is not affected by any of this: the
device's own clock does it, and Flow only moves the data.

## Tests of a diagram

A flow test file can hold a test of a diagram beside the message tests. It sets the diagram's
controls, runs it once with the real diagram engine, and says what its indicators hold:

```yaml
tests:
  - name: weighs and flags a heavy load
    diagram:
      name: Scale logger          # the diagram's name or id
      controls: {Limit: 10}       # by label or id, checked like an operator's entry
      expect:
        Weight: 12.5              # a number matches to within a millionth
        Heavy: true
        Reading: {min: 12, max: 13}
```

A control the diagram does not have, a value it refuses, an indicator that is not one, a name two things share and a diagram that cannot run are errors with the reason. A diagram with a node that would reach outside the test is refused, because a diagram test has no stand-in for it. That covers a serial port, an instrument, a data acquisition device, MQTT out, a HotLoop write and a log file. A scripted serial device, to test a cable pull or a run of garbage frames, is not built.

## The error list in CI

`hotloop-flow test` and the deploy gate run the editor's check on every diagram in the flow file. A diagram that cannot run is listed as `--- DIAGRAM: <diagram>: <node> input <port>: <reason>` and fails the file even when every test passes. The JUnit report carries each one as an error of type `diagram`. A warning, such as a case structure with no default, is listed and the file still passes.

## Waveforms

A waveform is a block of evenly spaced samples that knows when it started and how far apart they are, as a record on the wire: `{"type": "waveform", "t0": "2026-11-14T12:00:00Z", "dt": 0.001, "y": [...], "attrs": {"unit_string": "V"}}`. `dia-wave` builds one from an array, taking the step from `dt`, else `rate`, else its setting, and the start from `t0`, else the moment it runs. `dia-wave-parts` takes one apart, including how long it spans. A waveform holds at most `maxSamples` samples (1,048,576 by default), and the rest are cut off and counted on `dropped`. The analysis nodes accept a waveform where they take an array, and they use its step. `dia-log-tdms` writes a waveform column as a channel with `wf_start_time`, `wf_increment`, `wf_samples` and the attributes as channel properties.

## Sub-diagrams

`dia-sub` is a diagram used as a node. Its inputs and outputs are the connector, each input a `dia-body-in` of that name in its body and each output a `dia-body-out`. An input is required unless its name ends in `?` (optional) or `~` (recommended: it runs without it and deploy warns when it is not wired). Select nodes and make a sub-diagram from them (`POST /diagrams/{id}/sub`). The nodes move into a new body tab and a `dia-sub` takes their place. The connector is worked out from the wires that cross the edge of the selection: an input for each source output that feeds the selection, and an output for each selected output that feeds the nodes outside. The wires outside are reconnected, so a run gives the answers it gave before.

## Shared record types

A record type is named once, on a diagram tab's settings under `types`. Every `dia-bundle` or `dia-field` that sets `shape` to its name is checked against that one definition:

```json
{"types": {"Reading": {"fields": {"pressure": "number", "ok": "boolean", "state": {"enum": ["idle", "run"]}}}}}
```

A field is `number`, `integer`, `boolean`, `string`, `timestamp`, `array`, `waveform`, `record:Name` (another shared type) or an enum. Rename a field in the definition and every bundle that still uses the old name is a problem at the next deploy. It appears in the same error list as an unwired input, naming the node and the field. A bundle holds each value to its field's kind when it runs, and the error wire carries a value that does not fit. `Set.Schema` gives the same type as JSON Schema, which is what typed wires check.

## Rotation and retention

`dia-log-text` and `dia-log-tdms` start a new file when the live one reaches `rotateMB` megabytes or `rotateHours` hours, and keep the newest `keep` finished files. The finished file takes the log's name with the time it was closed before the extension (`bench.csv` becomes `bench-20261114T120000Z.csv`). The log goes on in `bench.csv`, with a new header, or with the file properties written again for TDMS. Retention deletes only files that match that pattern, so the live log and any file that merely sits beside it stay. The age counts from when a run first writes to the file. The text log opens in a spreadsheet and the TDMS log is the binary format for big data.

## Editing a case structure and picking a diagram

A case structure's cases are rows of a case name and a diagram picker, with a second picker for the default case. The property that names the diagram a loop or a sub-diagram runs is a picker too. The pickers list the FlowLab diagrams of the flow file and store the tab's id. A name written by hand in an older flow file is shown as that tab and saved as its id, which the runtime reads the same way. The stored values are the same JSON as before (`cases` is an object of case name to diagram), so a flow file edited in the dialog and one edited by hand are the same file.

## Opening a sub-diagram in place

A sub-diagram node has a small box at its top right corner. Press it, or select the
node and press **Open in place** in the diagram bar, and the node is drawn
open where it was: a frame with the sub-diagram's name, its connector named on the
two edges (the inputs on the left, the outputs on the right, with the `after` and
`done` ports and the error wire like any node), and inside it the nodes and wires of
its body. Nothing opens in a second window and the tab you are on does not change.
Wires that led to the node lead to the frame's connector. A faint dashed line runs from each connector name to the body in or body out node of that name. The box in the
frame's title bar (or **Close in place**) closes it again.

What is drawn inside the frame is the body's own nodes, not a copy. Select one, drag it, double-click it for its properties, change its value or delete it, and you have edited the body as one undoable step. A deploy saves it. Moving the frame by its
title bar moves the sub-diagram node, and the body goes with it. A wire joins two nodes of one diagram, so a wire from a node outside to a node inside is refused in words. Wire to the connector on the frame. Zoom, pan, fit and the marquee work as they
do anywhere else.

Which sub-diagrams are open is how you are looking at the diagram. It is not in the flow file and it is not an undo step, and a reload closes every one, so opening one never changes what a deploy sends. A sub-diagram inside an open one has its own box and can
be opened too, three deep. A body that is already open somewhere is not opened a
second time, and a sub-diagram whose body leads back to a diagram that is already open
is drawn closed, so a diagram that contains itself cannot loop the editor. A body
named by nothing, or by a name two diagrams share, has no box, because the runtime
cannot find it either. Loops and case structures own bodies too and are not opened in
place yet.

## Making a sub-diagram in the editor

With nodes selected on a diagram, the bar's **Selection to sub-diagram** asks for a name, calls `POST /diagrams/{id}/sub` with the flow file the editor holds, and loads the answer as one undoable edit: the nodes move to a tab of their own and a sub-diagram node takes their place, with its inputs and outputs worked out from the wires that cross the selection. Nothing is saved until it is deployed.

## Replaying a run

Highlight execution slows a run down while it goes. **Replay last run**, at the bottom of the canvas, plays a run that is already over, from what it recorded, so you can follow it after the fact. It lights the wires and marks the nodes the way the live run did, one event at a time, at the speed you pick (Slow, Normal, Fast or Very fast), and when it ends the canvas shows what the run left. **Stop replay** ends it early. It changes nothing in the runtime and starts nothing: the button is off while a run is going, and a replay ends when you go to another tab.

Every run records its node starts and finishes and every value that crossed a wire, up to 20,000 events. A longer run keeps its first 20,000, says so when you replay it, and the replay shows that beginning, because a replay that began in the middle would have nothing to start from. Values are kept as the short previews the wires show, so an array of thousands of samples is its length and its first few values. The recording is the last run's, and a new run replaces it; it is not saved across a restart. `GET /diagrams/{id}/trace` is the same recording for a script.

## Tidy layout

The tab bar's **Tidy layout** lays out the nodes on view so data reads left to right and no wire runs through a node. A node's column is the longest chain of wires leading to it. A wire that skips columns gets a lane through them, nodes within a column are ordered to untangle the crossings, and then each long wire is checked along the curve it is actually drawn with against the nodes in the columns it crosses, and a node in the way is moved clear. The block keeps its top left corner, and the whole thing is one undoable edit. A loop in the wiring has its closing wire left out of the ranking, so it runs backward instead of making the layout loop.

## Wire names

A wire of a diagram is named at its middle, by the output it comes from (`sum`, `result`, `iterations`). Its type sits beside the name when either end declares one. Hovering the wire still shows the last value it carried.

## Zoom

The canvas zooms from 5 percent to 400 percent about the pointer. It reads its zoom as `data-zoom` on the canvas.

## Setting a panel object by name

`dia-panel-set` changes one property of a control or an indicator while the diagram runs, by the object's label (or its id). `visible` and `enabled` take true or false, `color` takes red, amber, green, blue, grey or default, `label` takes text, and `min` and `max` take a number for a number control. A disabled control refuses what an operator sets and a hidden object is not drawn, and the panel an operator has open follows. A name that matches no object, or more than one, is a problem at deploy when it is typed on the node. It is an error on the wire when it is wired in. A run starts from the panel as it was designed.

## Symbols

Every FlowLab node type is drawn with a symbol of our own at the middle of its body, beside its text label. A plus stands for math, a sigma for statistics, a sine for a waveform and a plug for a serial port. They are plain strokes drawn in `web/src/lib/symbols.ts`, and a test fails when a diagram node type names an icon that is not drawn.

## Writing to equipment: Safe writes

A diagram commands equipment one way: `dia-hotloop-write`. It sends its value to a tag in HotLoop (`device/tag`, set on the node or wired in) through HotLoop's Safe writes. Safe writes decides in its own order that writes are switched on, that the tag is armed and that the value is in range. Flow never writes to a machine itself. HotLoop records every attempt, refused or not, with the reason `flow:<diagram>/<node id>`, so its audit trail names the diagram and the node. A refusal is an error on the node's error wire with the gate's own reason (code 5006), and so is a HotLoop that cannot be reached. In both cases the write does not happen, and the node refuses to deploy without a HotLoop selected. The raw serial and instrument nodes talk to bench instruments (meters, supplies, loads), which have no tag in HotLoop, so they have a switch of their own (below).

## The instrument write switch

Reading an instrument changes nothing and is always open. Writing one can: a supply's output, a hipot's high voltage, a load's current. So every instrument starts with its writes **off**. A write from a diagram is refused until someone holding the `instrument.write` permission turns that instrument's writes on, one instrument at a time.

- **What counts as a write.** `dia-serial-write` is always a write. `dia-instr-query` is a read when its command is a query, meaning every SCPI statement in it ends in `?`, like `*IDN?` or `MEAS:VOLT?;MEAS:CURR?`. It is a write otherwise, as with `OUTP ON`, `VOLT 5`, `*RST`, or `VOLT 5;MEAS:VOLT?`. A command wired in is counted as one that may write.
- **Which instrument.** The instrument is its address, `tcp://host:port` or `serial:///dev/ttyUSB0`, with the serial settings left out. One instrument opened two ways is therefore one switch.
- **A refusal** is an error on the node's error wire (code 5007) saying writes to that instrument are switched off. The instrument never hears the command.
- **Turning it on.** `PUT /instruments/writes` with `{"instrument": "tcp://10.0.0.5:5025", "allowed": true, "note": "bench 2"}`, which needs `instrument.write` (an admin has it). It is kept in `instrument-writes.json` in the data directory, so a restart changes nothing. `GET /instruments` lists every instrument with a switch or a deployed diagram that would write to it, with who set it and the diagrams and nodes involved.
- **Audit.** Every switch change is `instrument.switch`. Every write a diagram makes is `instrument.write` or, when refused, `instrument.refused`, with the diagram, the node, the instrument and the command.
- **Deploy says.** A node that would write to an instrument is a note on the diagram, in the bar's **notes** and in the list `hotloop-flow test` prints. The note names the instrument and says its writes are off until someone turns them on. Flow files that only read are unchanged.

## Bringing a LabVIEW VI

Import a `.vi` in the editor's Import dialog (or `import_vi` over MCP, or `POST /flows/import-vi`). FlowLab reads what it can and lists, before anything is added, what it does not bring across. Read [docs/labview-import.md](labview-import.md): it
says exactly what comes across and what does not. The short version: the VI's name, description, version, front panel names and the VIs it calls come across, as a note on a flow of its own. The block diagram's wires and primitives do not, so
the diagram is yours to draw with those names beside it.
