#!/usr/bin/env python3
"""gen_spec_vectors.py: writes sparkplug/testdata/spec-vectors.json, the Sparkplug B golden vectors that are NOT made by any HotLoop encoder.

Every payload is built with Google's protobuf runtime for Python from sparkplug_b.proto, which is the Eclipse Sparkplug file (eclipse/tahu sparkplug_b/sparkplug_b.proto; this repo's copy
is identical to it, line for line apart from comments). The bytes of an array metric are packed the way the specification's own reference encoders pack them
(eclipse-sparkplug/sparkplug tck .../SparkplugBPayloadEncoder.java and eclipse/tahu java .../SparkplugBPayloadEncoder.java, which agree): numbers little endian and back to back, a
BooleanArray as a 4 byte little endian count then the bits packed most significant bit first, a StringArray as UTF-8 strings each ended by a zero byte, a DateTimeArray as 8 byte
little endian milliseconds. (Tahu's Python array_packer.py differs from both Java encoders: least significant bit first for booleans, and it hex-encodes strings. It is not used.)

Run: python3 gen_spec_vectors.py <sparkplug_b.proto> > spec-vectors.json   (needs `pip install protobuf grpcio-tools`)
Each entry: name, hex, seq, timestamp, and metrics stated in plain JSON, the form both test suites compare against.
"""
import json, struct, subprocess, sys, tempfile, os, importlib.util

proto = os.path.abspath(sys.argv[1])
tmp = tempfile.mkdtemp()
subprocess.check_call([sys.executable, "-m", "grpc_tools.protoc", "-I", os.path.dirname(proto), "--python_out", tmp, proto])
spec = importlib.util.spec_from_file_location("sparkplug_b_pb2", os.path.join(tmp, "sparkplug_b_pb2.py"))
pb = importlib.util.module_from_spec(spec); spec.loader.exec_module(pb)
P = pb.Payload

DT = dict(Int8=1, Int16=2, Int32=3, Int64=4, UInt8=5, UInt16=6, UInt32=7, UInt64=8, Float=9, Double=10, Boolean=11, String=12, DateTime=13, Text=14, UUID=15, DataSet=16, Bytes=17, File=18,
          Template=19, Int8Array=22, Int16Array=23, Int32Array=24, Int64Array=25, UInt8Array=26, UInt16Array=27, UInt32Array=28, UInt64Array=29, FloatArray=30, DoubleArray=31,
          BooleanArray=32, StringArray=33, DateTimeArray=34)
NAME = {v: k for k, v in DT.items()}

def pack_array(kind, vals):
    fmt = dict(Int8Array="b", Int16Array="h", Int32Array="i", Int64Array="q", UInt8Array="B", UInt16Array="H", UInt32Array="I", UInt64Array="Q", FloatArray="f", DoubleArray="d", DateTimeArray="Q")
    if kind in fmt:
        return struct.pack("<%d%s" % (len(vals), fmt[kind]), *vals)
    if kind == "BooleanArray":
        b = bytearray((len(vals) + 7) // 8)
        for i, v in enumerate(vals):
            if v:
                b[i // 8] |= 128 >> (i % 8)
        return struct.pack("<I", len(vals)) + bytes(b)
    if kind == "StringArray":
        return b"".join(s.encode("utf-8") + b"\x00" for s in vals)
    raise ValueError(kind)

def set_scalar(obj, dt, v):
    """obj has the oneof value fields of Metric, Parameter or DataSetValue."""
    n = NAME[dt]
    if n in ("Int8", "Int16", "Int32", "UInt8", "UInt16", "UInt32"):
        obj.int_value = v & 0xFFFFFFFF
    elif n in ("Int64", "UInt64", "DateTime"):
        obj.long_value = v & 0xFFFFFFFFFFFFFFFF
    elif n == "Float":
        obj.float_value = v
    elif n == "Double":
        obj.double_value = v
    elif n == "Boolean":
        obj.boolean_value = v
    elif n in ("String", "Text", "UUID"):
        obj.string_value = v
    else:
        raise ValueError(n)

def metric(m, name, dt, value=None, ts=None, alias=None, hist=False, trans=False, null=False):
    """Adds a scalar or array metric to payload or template m and returns its stated form."""
    x = m.metrics.add(); x.name = name; x.datatype = dt
    st = {"name": name, "datatype": dt}
    if alias is not None: x.alias = alias; st["alias"] = alias
    if ts is not None: x.timestamp = ts; st["timestamp"] = ts
    if hist: x.is_historical = True; st["historical"] = True
    if trans: x.is_transient = True; st["transient"] = True
    if null:
        x.is_null = True; st["null"] = True
        return st
    n = NAME[dt]
    if n.endswith("Array"):
        x.bytes_value = pack_array(n, value); st["array"] = value
    else:
        set_scalar(x, dt, value); st["value"] = value
    return st

vectors = []

def finish(name, p, seq, ts, metrics):
    p.timestamp = ts; p.seq = seq
    vectors.append({"name": name, "hex": p.SerializeToString().hex(), "seq": seq, "timestamp": ts, "metrics": metrics})

# 1. a DataSet
p = P(); mm = []
x = p.metrics.add(); x.name = "line/recipe_steps"; x.datatype = DT["DataSet"]; x.timestamp = 1700000000001
d = x.dataset_value; cols = ["step", "name", "temp", "ok"]; types = [DT["Int32"], DT["String"], DT["Float"], DT["Boolean"]]
d.num_of_columns = len(cols); d.columns.extend(cols); d.types.extend(types)
rows = [[1, "heat", 180.5, True], [2, "hold", 180.5, False]]
for r in rows:
    row = d.rows.add()
    for v, t in zip(r, types):
        e = row.elements.add(); set_scalar(e, t, v)
mm.append({"name": "line/recipe_steps", "datatype": 16, "timestamp": 1700000000001, "dataset": {"columns": cols, "types": [NAME[t] for t in types], "rows": rows}})
finish("a DataSet with four column types", p, 1, 1700000000000, mm)

# 2. a Template definition and an instance of it
p = P(); mm = []
x = p.metrics.add(); x.name = "Motor"; x.datatype = DT["Template"]
t = x.template_value; t.version = "1.0"; t.is_definition = True
sm = []
for nm, dt, v in (("speed", DT["Double"], 0.0), ("running", DT["Boolean"], False)):
    sm.append(metric(t, nm, dt, v))
pr = t.parameters.add(); pr.name = "rated"; pr.type = DT["Int32"]; pr.int_value = 1750
mm.append({"name": "Motor", "datatype": 19, "template": {"version": "1.0", "templateRef": "", "isDefinition": True, "metrics": sm, "parameters": [{"name": "rated", "datatype": DT["Int32"], "value": 1750}]}})
x = p.metrics.add(); x.name = "M1"; x.datatype = DT["Template"]
t = x.template_value; t.version = "1.0"; t.template_ref = "Motor"; t.is_definition = False
sm = [metric(t, "speed", DT["Double"], 1200.5), metric(t, "running", DT["Boolean"], True)]
mm.append({"name": "M1", "datatype": 19, "template": {"version": "1.0", "templateRef": "Motor", "isDefinition": False, "metrics": sm, "parameters": []}})
finish("a Template definition and an instance of it", p, 2, 1700000000000, mm)

# 3. every array datatype
p = P(); mm = []
for kind, vals in (("Int8Array", [-1, 2, 127]), ("Int16Array", [-300, 300]), ("Int32Array", [1, -2, 300000]), ("Int64Array", [-5, 5000000000]), ("UInt8Array", [1, 2, 255]),
                   ("UInt16Array", [1, 65535]), ("UInt32Array", [7, 4000000000]), ("UInt64Array", [9, 12345678901]), ("FloatArray", [1.5, -2.25]), ("DoubleArray", [0.5, -1000.0]),
                   ("BooleanArray", [True, False, True, True, False, False, True, False, True]), ("StringArray", ["a", "bc", "h\u00e9llo"]), ("DateTimeArray", [1700000000000, 1700000001000])):
    mm.append(metric(p, "arr/" + kind, DT[kind], vals, ts=1700000000002))
finish("every array datatype", p, 3, 1700000000000, mm)

# 4. null, historical and transient
p = P(); mm = []
mm.append(metric(p, "flags/null_int", DT["Int32"], null=True, ts=1700000000003))
mm.append(metric(p, "flags/null_string", DT["String"], null=True))
mm.append(metric(p, "flags/historical", DT["Double"], 2.5, ts=1699999990000, hist=True))
mm.append(metric(p, "flags/transient", DT["String"], "tmp", trans=True))
mm.append(metric(p, "flags/both", DT["Int32"], 7, ts=1699999990001, hist=True, trans=True))
mm.append(metric(p, "flags/alias", DT["Boolean"], True, alias=42))
finish("null, historical, transient and aliased metrics", p, 4, 1700000000000, mm)

json.dump(vectors, sys.stdout, indent=1, ensure_ascii=False)
print()
