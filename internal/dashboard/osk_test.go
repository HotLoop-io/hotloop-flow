package dashboard

// The on-screen keyboard's decisions (web/osk-logic.js), run in the same JavaScript engine the flows' function nodes run in. The page
// that draws the pad needs a browser; what the pad does to a number, a PIN, a line of text, and when it shows at all, does not, and is
// the part that has to be right. The cases are the ones HotLoop's own Glass tests (HotLoop-io/hotloop, web/test/osk.test.ts), so the two
// pads stay the same pad.

import (
	"strings"
	"testing"

	"github.com/dop251/goja"
)

func oskLogic(t *testing.T) *goja.Runtime {
	t.Helper()
	src, err := webFS.ReadFile("web/osk-logic.js")
	if err != nil {
		t.Fatal(err)
	}
	vm := goja.New()
	if _, err := vm.RunString(string(src)); err != nil {
		t.Fatalf("osk-logic.js: %v", err)
	}
	return vm
}

// oskCases is a JavaScript program that checks and reports what failed, one line each.
const oskCases = `
var K = GlassKeysLogic, bad = [];
function eq(a, b, what) { var x = JSON.stringify(a), y = JSON.stringify(b); if (x !== y) bad.push(what + ": got " + x + ", want " + y); }
function field(tag, attrs, extra) {
  attrs = attrs || {};
  var f = { tagName: tag, type: attrs.type, getAttribute: function (n) { return Object.prototype.hasOwnProperty.call(attrs, n) ? attrs[n] : null; }, closest: function () { return null; } };
  for (var k in (extra || {})) f[k] = extra[k];
  return f;
}
function input(attrs, extra) { return field("INPUT", attrs, extra); }
var none = { min: null, max: null, integer: false, decimals: null, unit: "" };
function lim(o) { var r = {}; for (var k in none) r[k] = none[k]; for (var j in o) r[j] = o[j]; return r; }
function press(start, keys, l, replace) {
  var buf = start, rep = !!replace;
  keys.forEach(function (k) { buf = K.pressNumber(buf, k, l || none, rep).buf; rep = false; });
  return buf;
}

// which pad a field gets
eq(K.modeOf(input({ type: "text" })), "text", "text");
eq(K.modeOf(input({ type: "password" })), "text", "password");
eq(K.modeOf(field("TEXTAREA")), "text", "textarea");
eq(K.modeOf(input({ type: "number" })), "number", "number");
eq(K.modeOf(input({ type: "text", inputmode: "decimal" })), "number", "decimal");
eq(K.modeOf(input({ type: "text", inputmode: "none", "data-osk-im": "decimal" })), "number", "decimal while the pad is up");
eq(K.modeOf(input({ type: "text", inputmode: "none", "data-osk-im": "" })), "text", "text while the pad is up");
["checkbox", "radio", "button", "submit", "file", "range", "color", "hidden", "date", "time", "datetime-local"].forEach(function (ty) { eq(K.modeOf(input({ type: ty })), null, ty); });
eq(K.modeOf(field("SELECT")), null, "select");
eq(K.modeOf(null), null, "null");
eq(K.modeOf(input({ type: "text", "data-osk": "off" })), null, "data-osk off");
eq(K.modeOf(input({ type: "text" }, { closest: function (s) { return s === "[data-osk-off]" ? {} : null; } })), null, "region off");
eq(K.modeOf(input({ type: "text" }, { disabled: true })), null, "disabled");
eq(K.modeOf(input({ type: "text" }, { readOnly: true })), null, "read only");

// limits
eq(K.limitsOf(input({ type: "number", min: "0", max: "100", step: "any" })), { min: 0, max: 100, integer: false, decimals: null, unit: "" }, "number input limits");
eq(K.limitsOf(input({ type: "number", min: "1", max: "50" })).integer, true, "no step is whole numbers");
eq(K.limitsOf(input({ type: "number", step: "0.5" })).integer, false, "half steps");
eq(K.limitsOf(input({ type: "number", step: "1" })).integer, true, "step 1");
eq(K.limitsOf(input({ type: "text", inputmode: "numeric" })).integer, true, "numeric hint");

// building a number
eq(press("", ["1", "2", "3"]), "123", "digits");
eq(press("", ["0", "5"]), "5", "zero gives way");
eq(press("", ["0", "dot", "5"]), "0.5", "zero point five");
eq(press("", ["dot", "5"]), "0.5", "leading point");
eq(press("", ["sign", "0", "5"]), "-5", "negative");
eq(press("", ["sign", "dot", "5"]), "-0.5", "negative fraction");
eq(press("", ["1", "dot", "5", "dot"]), "1.5", "one point");
eq(K.pressNumber("7", "dot", lim({ integer: true }), false), { buf: "7", refused: "integer" }, "whole numbers only");
eq(K.pressNumber("7", "dot", lim({ decimals: 0 }), false), { buf: "7", refused: "integer" }, "no decimals");
eq(press("", ["1", "dot", "2", "5"], lim({ decimals: 2 })), "1.25", "two decimals");
eq(K.pressNumber("1.25", "9", lim({ decimals: 2 }), false), { buf: "1.25", refused: "decimals" }, "a third decimal");
eq(press("12", ["sign"]), "-12", "sign on");
eq(press("-12", ["sign"]), "12", "sign off");
eq(K.pressNumber("12", "sign", lim({ min: 0, max: 100 }), false), { buf: "12", refused: "sign" }, "no sign below zero");
eq(K.canNegative(lim({ min: 0 })), false, "min 0");
eq(K.canNegative(lim({ min: -5 })), true, "min -5");
eq(K.canNegative(none), true, "no min");

// held to the range
var r0 = lim({ min: 0, max: 100 });
eq(press("", ["1", "0", "0"], r0), "100", "100 fits");
eq(K.pressNumber("100", "0", r0, false), { buf: "100", refused: "max" }, "1000 refused");
eq(K.pressNumber("99", "9", r0, false), { buf: "99", refused: "max" }, "999 refused");
eq(press("", ["5"], lim({ min: 10, max: 100 })), "5", "below the minimum on the way");
eq(K.problemOf("5", lim({ min: 10, max: 100 })), "low", "5 is low");
eq(K.problemOf("50", lim({ min: 10, max: 100 })), null, "50 is fine");
eq(K.problemOf("101", lim({ min: 10, max: 100 })), "high", "101 is high");
var neg = lim({ min: -20, max: 150 });
eq(press("", ["sign", "2", "0"], neg), "-20", "-20 fits");
eq(K.pressNumber("-20", "0", neg, false), { buf: "-20", refused: "max" }, "-200 refused");
eq(K.pressNumber("30", "sign", neg, false), { buf: "30", refused: "max" }, "-30 refused by the sign");
eq(press("", ["3", "0", "sign"], lim({ min: -50, max: -10 })), "-30", "an all negative range");
eq(K.problemOf("-5", lim({ min: -50, max: -10 })), "high", "-5 is above -10");

// the first key replaces what is there
eq(press("12.5", ["8"], none, true), "8", "replace with a digit");
eq(press("12.5", ["dot"], none, true), "0.", "replace with a point");
eq(press("12.5", ["back"], none, true), "12.", "backspace keeps the rest");
eq(press("12.5", ["sign"], none, true), "-12.5", "sign keeps the number");
eq(press("12.5", ["clear"], none, true), "", "clear");
eq(press("125", ["back"]), "12", "backspace");
eq(press("", ["back"]), "", "backspace on nothing");
eq(press("-5", ["back", "back"]), "", "backspace over a sign");
eq(K.pressNumber("123", "4", none, false, 3), { buf: "123", refused: "length" }, "maxlength");

// Enter
eq(K.problemOf("", none), null, "empty");
eq(K.problemOf("-", none), "nan", "a lone sign");
eq(K.problemOf(".", none), "nan", "a lone point");
eq(K.problemOf("1.", none), null, "a number with a point");
eq(K.problemOf("1e5", none), "nan", "an exponent");

// a PIN
var pin = ""; ["0", "5", "1", "2"].forEach(function (k) { pin = K.pressPin(pin, k).buf; });
eq(pin, "0512", "a PIN keeps its zero");
eq(K.pressPin("0512", "back").buf, "051", "pin backspace");
eq(K.pressPin("12", "dot"), { buf: "12", refused: "integer" }, "a point on a PIN");

// what a number input holds
eq(K.complete("12.5"), true, "12.5");
eq(K.complete("12."), false, "12.");
eq(K.storable("12.", true), "12", "12. stores 12");
eq(K.storable("-", true), null, "- stores nothing");
eq(K.storable("-", false), "-", "text keeps it");
eq(K.storable("1.0", true), "1.0", "1.0 stays 1.0");

// text
eq(K.insertAt("abc", 3, 3, "d"), { value: "abcd", caret: 4 }, "append");
eq(K.insertAt("abc", 1, 1, "X"), { value: "aXbc", caret: 2 }, "insert");
eq(K.insertAt("abc", 0, 3, "z"), { value: "z", caret: 1 }, "replace");
eq(K.insertAt("abc", 3, 3, "d", 3), null, "full");
eq(K.insertAt("ab", 2, 2, "cd", 3), { value: "abc", caret: 3 }, "cut to fit");
eq(K.backspaceAt("abc", 3, 3), { value: "ab", caret: 2 }, "backspace");
eq(K.backspaceAt("abc", 1, 3), { value: "a", caret: 1 }, "backspace a selection");
eq(K.backspaceAt("abc", 0, 0), null, "backspace at the start");
eq(K.backspaceAt("a😀", 3, 3), { value: "a", caret: 1 }, "backspace over a pair");

// when it shows
function env(o) { var e = { setting: "auto", panel: false, pointer: "none", mobileOS: false }; for (var k in o) e[k] = o[k]; return e; }
eq(K.wants("text", env({ setting: "off", panel: true, pointer: "touch" })), false, "off is off");
eq(K.wants("text", env({ panel: true, pointer: "mouse" })), true, "a touch only screen");
eq(K.wants("number", env({ setting: "always", pointer: "mouse" })), true, "always");
eq(K.wants("text", env({ pointer: "touch" })), true, "a finger");
eq(K.wants("number", env({ pointer: "pen" })), true, "a pen");
eq(K.wants("text", env({ pointer: "mouse" })), false, "a mouse");
eq(K.wants("text", env({ pointer: "none" })), false, "no pointer");
eq(K.wants("text", env({ pointer: "touch", mobileOS: true })), false, "a phone keeps its keyboard for text");
eq(K.wants("number", env({ pointer: "touch", mobileOS: true })), true, "a phone gets the number pad");
eq(K.wants("text", env({ panel: true, mobileOS: true })), true, "a panel is a panel");
eq(K.isMobileOS("Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 Chrome/126 Mobile Safari/537.36"), true, "android");
eq(K.isMobileOS("Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148"), true, "ipad");
eq(K.isMobileOS("Mozilla/5.0 (X11; Linux x86_64; rv:130.0) Gecko/20100101 Firefox/130.0"), false, "linux firefox");

// the setting
eq(K.settingFrom("", null), { setting: "auto", fromAddress: false }, "default");
eq(K.settingFrom("?x=1", "off"), { setting: "off", fromAddress: false }, "stored");
eq(K.settingFrom("?keys=off", "always"), { setting: "off", fromAddress: true }, "address beats stored");
eq(K.settingFrom("?keys=on", null), { setting: "always", fromAddress: true }, "on is always");
eq(K.settingFrom("?keys=nonsense", "always"), { setting: "always", fromAddress: false }, "nonsense");
eq(K.settingFrom("", "garbage"), { setting: "auto", fromAddress: false }, "garbage");

// layouts
eq(K.textLayout("en").letters.map(function (r) { return r.join(""); }), ["qwertyuiop", "asdfghjkl", "zxcvbnm"], "qwerty");
eq(K.textLayout("de-AT").letters[0].join(""), "qwertzuiop", "qwertz");
eq(K.textLayout("fr").letters[0].join(""), "azertyuiop", "azerty");
eq(K.textLayout("es").accents.indexOf("ñ") >= 0, true, "spanish ñ");
eq(K.textLayout("nb").accents.indexOf("ø") >= 0, true, "norwegian ø");
eq(K.textLayout("en").accents, [], "english has none");
["en", "de", "fr", "es", "it", "nb", "vi", "bg", "el"].forEach(function (l) {
  var lay = K.textLayout(l), all = [].concat.apply([], lay.letters).concat(lay.accents), seen = {};
  all.forEach(function (c) { if (seen[c]) bad.push(l + " draws " + c + " twice"); seen[c] = 1; });
});
var syms = [].concat.apply([], K.SYMBOL_ROWS);
["-", "_", "/", ":", ".", "@", "#", "%", "+", "=", '"', "'", "(", ")", "[", "]", "{", "}"].forEach(function (c) { if (syms.indexOf(c) < 0) bad.push("the symbols page lacks " + c); });
eq(K.SYMBOL_ROWS[0].join(""), "1234567890", "digits row");
bad.join("\n");
`

func TestTheOnScreenKeyboardDecidesWhatEachKeyDoes(t *testing.T) {
	vm := oskLogic(t)
	v, err := vm.RunString(oskCases)
	if err != nil {
		t.Fatalf("running the cases: %v", err)
	}
	if got := strings.TrimSpace(v.String()); got != "" {
		t.Errorf("the on-screen keyboard's logic:\n%s", got)
	}
}

// The page loads the keyboard and says so in every language it speaks, and the pad's words are in every catalog.
func TestTheGlassPageLoadsTheKeyboardAndSpeaksItsWordsInEveryLanguage(t *testing.T) {
	index, err := webFS.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`src="osk-logic.js"`, `src="osk.js"`, `id="keys"`} {
		if !strings.Contains(string(index), want) {
			t.Errorf("index.html is missing %s", want)
		}
	}
	// osk-logic.js has to come before osk.js, which reads it.
	if strings.Index(string(index), "osk-logic.js") > strings.Index(string(index), `src="osk.js"`) {
		t.Error("osk.js loads before osk-logic.js")
	}
	words := []string{"osk_keyboard", "osk_numpad", "osk_hide", "osk_backspace", "osk_clear", "osk_enter", "osk_space", "osk_shift", "osk_symbols", "osk_letters",
		"osk_plus_minus", "osk_point", "osk_range", "osk_from", "osk_up_to", "osk_not_a_number", "osk_lowest", "osk_highest", "osk_mode_auto", "osk_mode_always",
		"osk_mode_off", "osk_set_by_address"}
	files, err := webFS.ReadDir("web/i18n")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 14 {
		t.Fatalf("%d catalogs, want English and thirteen languages", len(files))
	}
	for _, f := range files {
		b, err := webFS.ReadFile("web/i18n/" + f.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range words {
			if !strings.Contains(string(b), `"`+w+`"`) {
				t.Errorf("%s has no %s", f.Name(), w)
			}
		}
	}
	app, _ := webFS.ReadFile("web/app.js")
	for _, w := range words {
		if !strings.Contains(string(app), w+":") {
			t.Errorf("app.js's English has no %s", w)
		}
	}
}
