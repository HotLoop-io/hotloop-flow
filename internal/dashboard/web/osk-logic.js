// The on-screen keyboard's decisions for HotLoop Glass, with no page in them so a Go test can run every one: which field gets which
// pad, whether the pad shows at all, what a key press does to a number or a line of text, and what a number may be. osk.js draws the
// pad and carries the keys to the field; this file is the part that has to be right.
//
// This is the same logic HotLoop's own Glass has (HotLoop-io/hotloop, web/src/kit/osk/logic.ts), kept in step with it by hand and
// tested here with the same cases.
//
// A shop-floor box runs Firefox in kiosk mode on Linux, and that browser has no soft keyboard of its own, so an operator at a touch
// screen could not type a setpoint into a Glass screen.
var GlassKeysLogic = (function () {
  "use strict";

  // Inputs that are not typed into: a box, a button, a file, a slider, and the dates and times the browser draws its own picker for.
  var NOT_TYPED = ["checkbox", "radio", "button", "submit", "reset", "image", "file", "range", "color", "hidden", "date", "time", "datetime-local", "month", "week"];

  function attr(el, name) { var v = el.getAttribute(name); return v === undefined ? null : v; }
  function first(a, b) { return a !== null && a !== undefined ? a : b; }

  // modeOf is the pad a field gets: "text", "number" or "pin", or null for none. A page can say it outright with data-osk, or mark
  // a whole region data-osk-off. Without that a number input and a field that asks for a decimal or numeric keyboard get the number
  // pad, and every other typed field gets the keyboard.
  function modeOf(el) {
    if (!el) return null;
    var tag = String(el.tagName || "").toUpperCase();
    if (tag !== "INPUT" && tag !== "TEXTAREA") return null;
    if (el.disabled || el.readOnly) return null;
    var said = String(attr(el, "data-osk") || "").toLowerCase();
    if (said === "off") return null;
    if (el.closest && el.closest("[data-osk-off]")) return null;
    if (tag === "TEXTAREA") return "text";
    var type = String(el.type || attr(el, "type") || "text").toLowerCase();
    if (NOT_TYPED.indexOf(type) >= 0) return null;
    if (said === "pin" || said === "number" || said === "text") return said;
    if (type === "number") return "number";
    // The pad hands the browser's own hint back when it closes and keeps the original here while it is open.
    var hint = String(first(attr(el, "data-osk-im"), attr(el, "inputmode")) || "").toLowerCase();
    if (hint === "decimal" || hint === "numeric") return "number";
    return "text";
  }

  function num(s) {
    if (s === null || s === undefined || String(s).trim() === "") return null;
    var n = Number(s);
    return isFinite(n) ? n : null;
  }

  // limitsOf is what a number may be, read from the field: min and max, whole numbers only, how many decimals.
  function limitsOf(el) {
    var type = String(el.type || attr(el, "type") || "text").toLowerCase();
    var number = type === "number";
    var min = first(num(attr(el, "data-osk-min")), number ? num(attr(el, "min")) : null);
    var max = first(num(attr(el, "data-osk-max")), number ? num(attr(el, "max")) : null);
    var hint = String(first(attr(el, "data-osk-im"), attr(el, "inputmode")) || "").toLowerCase();
    var stepText = first(attr(el, "data-osk-step"), attr(el, "step"));
    var step = num(stepText);
    // A number input with no step takes whole numbers, which is what the browser itself checks it against.
    var integer = attr(el, "data-osk-integer") === "true" || hint === "numeric" || (number && stepText === null) ||
      (step !== null && step >= 1 && Math.floor(step) === step);
    return { min: min, max: max, integer: integer, decimals: num(attr(el, "data-osk-decimals")), unit: attr(el, "data-osk-unit") || "" };
  }

  function canNegative(lim) { return lim.min === null || lim.min < 0; }

  // complete is a finished number the way a number input stores it: digits, a sign, one point with digits after it.
  function complete(buf) { return buf === "" || /^-?\d+(\.\d+)?$/.test(buf); }

  // A value that is already past the biggest the field allows can only get bigger by another digit, so that digit is refused.
  // A value below the smallest is not refused: 5 on its way to 50 is below a minimum of 10 for one key press.
  function overshoots(v, lim) {
    return (v > 0 && lim.max !== null && lim.max >= 0 && v > lim.max) || (v < 0 && lim.min !== null && lim.min <= 0 && v < lim.min);
  }

  // pressNumber is one key press on a number. key is "0" to "9", "dot", "sign", "back" or "clear". replace is true until the first key
  // after the pad opens on a field that already has a value: that first key starts a new number (or flips the sign, or deletes a
  // digit) instead of adding to the old one. It answers { buf, refused }, refused being null, "max", "decimals", "length",
  // "integer" or "sign".
  function pressNumber(buf, key, lim, replace, maxLength) {
    maxLength = maxLength || 0;
    function keep(refused) { return { buf: buf, refused: refused }; }
    var base = replace ? "" : buf;
    if (key === "clear") return { buf: "", refused: null };
    if (key === "back") return { buf: (replace ? buf : base).slice(0, -1), refused: null };
    if (key === "sign") {
      if (!canNegative(lim)) return keep("sign");
      var flipped = buf.charAt(0) === "-" ? buf.slice(1) : "-" + buf;
      if (flipped !== "-" && overshoots(Number(flipped), lim)) return keep("max");
      return { buf: flipped, refused: null };
    }
    if (key === "dot") {
      if (lim.integer || lim.decimals === 0) return keep("integer");
      if (base.indexOf(".") >= 0) return keep("decimals");
      var withDot = base === "" || base === "-" ? base + "0." : base + ".";
      if (maxLength > 0 && withDot.length > maxLength) return keep("length");
      return { buf: withDot, refused: null };
    }
    var next = base;
    if (next === "0") next = key;
    else if (next === "-0") next = "-" + key;
    else next += key;
    if (maxLength > 0 && next.length > maxLength) return keep("length");
    var dot = next.indexOf(".");
    if (lim.decimals !== null && dot >= 0 && next.length - dot - 1 > lim.decimals) return keep("decimals");
    if (overshoots(Number(next), lim)) return keep("max");
    return { buf: next, refused: null };
  }

  // pressPin is one key press on a PIN or a badge number. Every digit stays where it was typed, leading zeros included, because "0512"
  // and "512" are different codes.
  function pressPin(buf, key, maxLength) {
    maxLength = maxLength || 0;
    if (key === "clear") return { buf: "", refused: null };
    if (key === "back") return { buf: buf.slice(0, -1), refused: null };
    if (!/^\d$/.test(key)) return { buf: buf, refused: "integer" };
    if (maxLength > 0 && buf.length >= maxLength) return { buf: buf, refused: "length" };
    return { buf: buf + key, refused: null };
  }

  // problemOf is what is wrong with a number as it stands, for the Enter key to refuse on: null, "nan", "low" or "high". An empty field is
  // not a problem: nothing was entered.
  function problemOf(buf, lim) {
    if (buf === "") return null;
    if (!/^-?(\d+\.?\d*|\.\d+)$/.test(buf)) return "nan";
    var n = Number(buf);
    if (!isFinite(n)) return "nan";
    if (lim.min !== null && n < lim.min) return "low";
    if (lim.max !== null && n > lim.max) return "high";
    return null;
  }

  // storable is the text a number input stores for a number typed so far: the number itself. "1." and "-" are not stored until they are finished.
  function storable(buf, numberInput) {
    if (!numberInput) return buf;
    if (complete(buf)) return buf;
    if (/^-?\d+\.$/.test(buf)) return buf.slice(0, -1);
    return null;
  }

  // insertAt puts text at a caret or over a selection, cut to maxLength. Null when nothing fits.
  function insertAt(value, start, end, text, maxLength) {
    maxLength = maxLength || 0;
    var add = text;
    if (maxLength > 0) {
      var room = maxLength - (value.length - (end - start));
      if (room <= 0) return null;
      if (add.length > room) add = add.slice(0, room);
    }
    if (add === "") return null;
    return { value: value.slice(0, start) + add + value.slice(end), caret: start + add.length };
  }

  // backspaceAt takes the selection, or the character before the caret (a whole pair when it is one character drawn in two halves).
  function backspaceAt(value, start, end) {
    if (start !== end) return { value: value.slice(0, start) + value.slice(end), caret: start };
    if (start <= 0) return null;
    var from = start - 1;
    var lo = value.charCodeAt(from);
    if (lo >= 0xdc00 && lo <= 0xdfff && from > 0) {
      var hi = value.charCodeAt(from - 1);
      if (hi >= 0xd800 && hi <= 0xdbff) from--;
    }
    return { value: value.slice(0, from) + value.slice(start), caret: from };
  }

  // wants is whether the pad shows. env is { setting: "auto"|"always"|"off", panel, pointer: "touch"|"pen"|"mouse"|"none", mobileOS }.
  // Off never. Always, and a screen that is only a touch screen, always. Otherwise a touch (or a pen) shows it, because that is a person
  // with no keyboard to hand; a mouse does not. A phone or tablet already has a keyboard of its own for text, so there the pad is for
  // numbers only.
  function wants(mode, env) {
    if (env.setting === "off") return false;
    if (env.setting === "always" || env.panel) return true;
    if (env.pointer !== "touch" && env.pointer !== "pen") return false;
    if (mode === "text" && env.mobileOS) return false;
    return true;
  }

  function isMobileOS(ua) {
    return /Android|iPhone|iPad|iPod/i.test(ua) || (/Macintosh/.test(ua) && /Mobile/.test(ua));
  }

  // settingFrom reads ?keys= from an address, or the stored choice. The address wins, because one panel's address is where that panel is
  // set up. It answers { setting, fromAddress }.
  function settingFrom(search, stored) {
    var m = /[?&]keys=([^&#]*)/.exec(search || "");
    var asked = m ? decodeURIComponent(m[1]).toLowerCase() : "";
    if (asked === "off" || asked === "auto") return { setting: asked, fromAddress: true };
    if (asked === "always" || asked === "on") return { setting: "always", fromAddress: true };
    if (stored === "off" || stored === "always" || stored === "auto") return { setting: stored, fromAddress: false };
    return { setting: "auto", fromAddress: false };
  }

  // The text keyboard's keys: Latin letters in the arrangement the language's keyboards use, with the language's own letters in a row of their own.
  var QWERTY = ["qwertyuiop", "asdfghjkl", "zxcvbnm"];
  var ROWS = {
    de: ["qwertzuiop", "asdfghjkl", "yxcvbnm"],
    fr: ["azertyuiop", "qsdfghjklm", "wxcvbn"],
    bg: ["явертъуиоп", "асдфгхйкл", "зьцжбнм"],
    el: ["ςερτυθιοπ", "ασδφγηξκλ", "ζχψωβνμ"]
  };
  var ACCENTS = { es: "áéíóúñü¿¡", fr: "éèêàùçôîïœ", de: "äöüß", it: "àèéìòù", nb: "æøå", vi: "ăâêôơưđ", bg: "чшщю", el: "άέήίόύώ" };

  function textLayout(lng) {
    var code = String(lng || "en").split("-")[0].toLowerCase();
    var rows = ROWS[code] || QWERTY;
    return { letters: rows.map(function (r) { return Array.from(r); }), accents: Array.from(ACCENTS[code] || "") };
  }

  // The symbols page: what a tag name, an address or a URL needs that the letters do not have.
  var SYMBOL_ROWS = ["1234567890", "-/:;()_@\"&", ".,?!'#%+=*", "<>[]{}\\|^~"].map(function (r) { return Array.from(r); });

  return {
    modeOf: modeOf, limitsOf: limitsOf, canNegative: canNegative, complete: complete, pressNumber: pressNumber, pressPin: pressPin,
    problemOf: problemOf, storable: storable, insertAt: insertAt, backspaceAt: backspaceAt, wants: wants, isMobileOS: isMobileOS,
    settingFrom: settingFrom, textLayout: textLayout, SYMBOL_ROWS: SYMBOL_ROWS
  };
})();
