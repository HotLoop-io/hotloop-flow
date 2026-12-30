// The on-screen keyboard and number pad for HotLoop Glass. One of these serves the whole page: it listens for a tap on any field, so the
// numeric widget's box and the text input take it without each one asking.
//
// A shop-floor box runs Firefox in kiosk mode on Linux, and that browser has no soft keyboard of its own, so an operator at a touch
// screen could not type a setpoint into a Glass screen. What the pad does, and when it shows, is decided in osk-logic.js (and tested
// there). This file draws it and carries the keys to the field:
//
//  - A key press is an ordinary edit of the field followed by an input event, so a widget hears it the way it hears a keyboard. A pad
//    key never takes focus from the field.
//  - Enter does what Enter does on a keyboard: the widget's own Enter handling runs, then the pad closes. Escape, the hide key and a tap
//    outside close it too, and a tap on the field brings it back.
//  - A numeric widget's min and max hold the number: a digit that could only take it past the maximum is refused, and Enter on a number
//    outside the range stays open and says so.
//  - A phone or tablet already has a keyboard for text, so there the pad is for numbers only. A touch shows it elsewhere, and
//    ?keys=off in the address, or the choice in the page's top bar, turns it off.
(function () {
  "use strict";
  var K = GlassKeysLogic;
  var STORE = "hotloop-flow.keys";
  var lastPointer = "none", lastPointerAt = 0;
  var dismissed = new WeakSet();
  // Whether the press a click belongs to began on a field or on the pad: opening the pad moves the page, and a click whose lift lands elsewhere is still the tap that opened it.
  var downOnField = false;
  // A press is in progress anywhere on the page: pressing a button moves focus to it, which is not the person leaving the field.
  var pressing = false;
  var st = null; // { el, mode, page, shift, buf, replace, note, lim, label, masked, committed }
  var box = null, watch = null, repeat = null, internal = false, shakeId = "";

  function t(key) { return typeof window.glassT === "function" ? window.glassT(key) : key; }
  function lng() { return typeof window.glassLang === "function" ? window.glassLang() : "en"; }
  function fill(s, vars) { return s.replace(/\{\{(\w+)\}\}/g, function (_, k) { return String(vars[k]); }); }
  function stored() { try { return localStorage.getItem(STORE); } catch (e) { return null; } }
  function setting() { return K.settingFrom(location.search, stored()).setting; }
  function ua() { return navigator.userAgent || ""; }

  // A browser in kiosk mode on a touch screen draws the page edge to edge. Such a box has no keyboard, and some of them report a finger as
  // a mouse, so the screen's own shape stands in for the pointer.
  function touchOnlyScreen() {
    return navigator.maxTouchPoints > 0 && !K.isMobileOS(ua()) && window.innerWidth >= screen.width && window.innerHeight >= screen.height;
  }
  function pointer() { return Date.now() - lastPointerAt < 1500 ? lastPointer : "none"; }
  function env() { return { setting: setting(), panel: touchOnlyScreen(), pointer: pointer(), mobileOS: K.isMobileOS(ua()) }; }

  // The browser's own keyboard (a phone's, a tablet's, Windows' touch keyboard) must not come up under ours. inputmode="none" is the
  // standard way to say so, and it goes back to what the field had when the pad closes.
  function quiet(el) {
    if (el.getAttribute("data-osk-im") !== null) return;
    el.setAttribute("data-osk-im", el.getAttribute("inputmode") || "");
    el.setAttribute("inputmode", "none");
  }
  function restore(el) {
    var was = el.getAttribute("data-osk-im");
    if (was === null) return;
    if (was === "") el.removeAttribute("inputmode"); else el.setAttribute("inputmode", was);
    el.removeAttribute("data-osk-im");
  }
  function fieldOf(n) { return n && (n.tagName === "INPUT" || n.tagName === "TEXTAREA") ? n : null; }
  function labelOf(el) {
    var a = el.getAttribute("aria-label");
    if (a) return a;
    var l = el.labels && el.labels[0] && el.labels[0].textContent;
    if (l && l.trim()) return l.replace(/\s+/g, " ").trim();
    return el.getAttribute("placeholder") || "";
  }

  function consider(el, how) {
    var m = K.modeOf(el);
    if (!m || !K.wants(m, env())) { if (st && st.el !== el) close(false); return; }
    if (how === "focus" && dismissed.has(el)) return;
    open(el, m);
  }

  function open(el, m) {
    if (st && st.el === el) return;
    if (st) close(false);
    var numeric = m === "number";
    st = {
      el: el, mode: m === "pin" ? "text" : m, page: "letters", shift: "off", buf: el.value, note: "",
      lim: numeric ? K.limitsOf(el) : { min: null, max: null, integer: false, decimals: null, unit: el.getAttribute("data-osk-unit") || "" },
      label: labelOf(el), masked: el.type === "password", committed: el.value,
      // A number that is already there is replaced by the first key, which is how a setpoint panel works: tap, type the new one.
      replace: numeric && el.value !== ""
    };
    quiet(el);
    document.body.classList.add("osk-open");
    build();
    watch = setInterval(check, 250);
    reveal();
  }

  function close(dismiss) {
    var s = st;
    if (!s) return;
    stopRepeat();
    commit();
    restore(s.el);
    clearInterval(watch); watch = null;
    document.body.classList.remove("osk-open");
    document.documentElement.style.setProperty("--osk-h", "0px");
    if (box && box.parentNode) box.parentNode.removeChild(box);
    box = null;
    st = null;
    if (dismiss) dismissed.add(s.el);
  }

  // A field that was taken out of the page or lost focus without telling anybody closes the pad.
  function check() {
    if (!st) return;
    var el = st.el;
    if (!el.isConnected || el.disabled || el.readOnly || (!pressing && document.activeElement !== el && !(box && box.contains(document.activeElement)))) close(false);
  }

  // The field being typed into is never under the keys: the page gets the pad's height as bottom padding and scrolls the field clear.
  function reveal() {
    if (!st || !box) return;
    var el = st.el;
    document.documentElement.style.setProperty("--osk-h", Math.ceil(box.getBoundingClientRect().height) + "px");
    requestAnimationFrame(function () {
      if (!st || st.el !== el || !box) return;
      el.scrollIntoView({ block: "nearest", inline: "nearest" });
      var top = window.innerHeight - box.getBoundingClientRect().height;
      var gap = el.getBoundingClientRect().bottom + 16 - top;
      if (gap > 0) window.scrollBy(0, gap);
    });
  }

  // ---- what the keys do to the field --------------------------------------------------------------------------------

  function announce(el, inputType, data) {
    internal = true;
    try { el.dispatchEvent(new InputEvent("input", { bubbles: true, inputType: inputType, data: data })); } finally { internal = false; }
  }
  function setValue(el, value, caret, inputType, data) {
    if (el.value !== value) el.value = value;
    if (caret !== null) { try { el.setSelectionRange(caret, caret); } catch (e) { /* a number or an email field has no caret to move */ } }
    announce(el, inputType, data);
    st.buf = el.value;
  }
  function selection(el) {
    try { if (el.selectionStart !== null && el.selectionEnd !== null) return [el.selectionStart, el.selectionEnd]; } catch (e) { /* no caret on this kind of field */ }
    return [el.value.length, el.value.length];
  }
  function typeText(s) {
    var el = st.el, sel = selection(el);
    var r = K.insertAt(el.value, sel[0], sel[1], s, el.maxLength > 0 ? el.maxLength : 0);
    if (!r) { shake("c:" + s); return; }
    setValue(el, r.value, r.caret, "insertText", s);
  }
  function backspace() {
    var el = st.el, sel = selection(el);
    var r = K.backspaceAt(el.value, sel[0], sel[1]);
    if (r) setValue(el, r.value, r.caret, "deleteContentBackward", null);
  }
  function shake(id) {
    shakeId = id;
    if (!box) return;
    var b = box.querySelector('[data-osk-key="' + id.replace(/"/g, '\\"') + '"]');
    if (b) { b.classList.remove("shake"); void b.offsetWidth; b.classList.add("shake"); }
  }
  function message(kind) {
    if (kind === "nan") return t("osk_not_a_number");
    if (kind === "low" || kind === "min") return fill(t("osk_lowest"), { min: st.lim.min });
    return fill(t("osk_highest"), { max: st.lim.max });
  }

  function textKey(id) {
    if (id === "back") return backspace();
    if (id === "space") return typeText(" ");
    if (id === "shift") { st.shift = st.shift === "off" ? "once" : st.shift === "once" ? "lock" : "off"; build(); return; }
    if (id === "page") { st.page = st.page === "letters" ? "symbols" : "letters"; build(); reveal(); return; }
    if (id.indexOf("c:") === 0) {
      var ch = id.slice(2);
      if (st.page === "letters" && st.shift !== "off") ch = ch.toLocaleUpperCase(lng());
      typeText(ch);
      if (st.shift === "once") { st.shift = "off"; build(); }
    }
  }

  // A number is kept as the text the person built (the readout shows it, "1." and "-" included). A number input cannot hold a
  // half-made number, so it gets the last whole one.
  function numKey(id) {
    var el = st.el, was = st.buf;
    var r = K.pressNumber(st.buf, id, st.lim, st.replace, el.maxLength > 0 ? el.maxLength : 0);
    if (r.refused) {
      st.note = r.refused === "max" ? message(st.buf.charAt(0) === "-" || id === "sign" ? "min" : "high") : "";
      shake(id);
      paint();
      return;
    }
    st.note = "";
    st.replace = false;
    st.buf = r.buf;
    var kept = K.storable(r.buf, el.type === "number");
    if (kept !== null && kept !== el.value) setValue(el, kept, null, was.length > r.buf.length ? "deleteContentBackward" : "insertText", null);
    st.buf = r.buf;
  }

  function commit() {
    if (!st || st.el.value === st.committed) return;
    st.committed = st.el.value;
    st.el.dispatchEvent(new Event("change", { bubbles: true }));
  }

  // Native implicit submission, for a field inside a form.
  function submitForm(form) {
    var els = Array.prototype.slice.call(form.elements);
    var button = els.filter(function (x) { return (x.tagName === "BUTTON" || x.tagName === "INPUT") && x.type === "submit"; })[0];
    if (button) { if (!button.disabled) form.requestSubmit(button); return; }
    var typed = els.filter(function (x) { return x.tagName === "INPUT" && ["checkbox", "radio", "button", "submit", "reset", "image", "file", "range", "color", "hidden"].indexOf(x.type) < 0; });
    if (typed.length === 1) form.requestSubmit();
  }

  function enter() {
    var el = st.el;
    if (st.mode === "number") {
      var p = K.problemOf(st.buf, st.lim);
      if (p) { st.note = message(p); shake("enter"); paint(); return; }
    }
    if (el.tagName === "TEXTAREA") { typeText("\n"); return; }
    var ev = new KeyboardEvent("keydown", { key: "Enter", code: "Enter", keyCode: 13, which: 13, bubbles: true, cancelable: true });
    var handled = !el.dispatchEvent(ev);
    if (!el.isConnected) { close(false); return; }
    commit();
    var form = el.form;
    close(true);
    if (!handled && form && form.isConnected) submitForm(form);
  }

  function fire(id) {
    if (!st) return;
    if (id === "hide") return close(true);
    if (id === "enter") return enter();
    if (st.mode === "text") textKey(id); else numKey(id);
    paint();
  }

  function stopRepeat() { clearTimeout(repeat); clearInterval(repeat); repeat = null; }

  // ---- drawing --------------------------------------------------------------------------------------------------------

  function mk(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined) n.textContent = text;
    return n;
  }
  function key(id, show, aria, cls, off) {
    var b = mk("button", "osk-key" + (cls ? " " + cls : "") + (off ? " off" : ""), show);
    b.type = "button"; b.tabIndex = -1;
    b.setAttribute("data-osk-key", id);
    if (aria) b.setAttribute("aria-label", aria);
    if (off) b.setAttribute("aria-disabled", "true");
    return b;
  }
  function upper(s) { return st.page === "letters" && st.shift !== "off" ? s.toLocaleUpperCase(lng()) : s; }

  function title() { return st.mode === "number" ? t("osk_numpad") : t("osk_keyboard"); }

  function pad() {
    var wrap, k;
    if (st.mode === "number") {
      wrap = mk("div", "osk-grid");
      ["7", "8", "9"].forEach(function (d) { wrap.appendChild(key(d, d)); });
      wrap.appendChild(key("back", "⌫", t("osk_backspace"), "fn"));
      ["4", "5", "6"].forEach(function (d) { wrap.appendChild(key(d, d)); });
      wrap.appendChild(key("clear", "C", t("osk_clear"), "fn"));
      ["1", "2", "3"].forEach(function (d) { wrap.appendChild(key(d, d)); });
      wrap.appendChild(key("enter", "↵", t("osk_enter"), "primary tall"));
      wrap.appendChild(key("sign", "±", t("osk_plus_minus"), "fn", !K.canNegative(st.lim)));
      wrap.appendChild(key("0", "0"));
      wrap.appendChild(key("dot", ".", t("osk_point"), "fn", st.lim.integer || st.lim.decimals === 0));
      return wrap;
    }
    var lay = K.textLayout(lng());
    wrap = mk("div", "osk-rows");
    function row(list) { var r = mk("div", "osk-row"); list.forEach(function (n) { r.appendChild(n); }); wrap.appendChild(r); }
    if (st.page === "letters") {
      row(K.SYMBOL_ROWS[0].map(function (d) { return key("c:" + d, d); }));
      if (lay.accents.length) row(lay.accents.map(function (a) { return key("c:" + a, upper(a), "", "accent"); }));
      lay.letters.forEach(function (letters, i) {
        var nodes = letters.map(function (c) { return key("c:" + c, upper(c)); });
        if (i === lay.letters.length - 1) {
          nodes.unshift(key("shift", "⇧", t("osk_shift"), "fn w15" + (st.shift !== "off" ? " on" : "")));
          nodes.push(key("back", "⌫", t("osk_backspace"), "fn w15"));
        }
        row(nodes);
      });
    } else {
      K.SYMBOL_ROWS.forEach(function (letters, i) {
        var nodes = letters.map(function (c) { return key("c:" + c, c); });
        if (i === 2) nodes.push(key("back", "⌫", t("osk_backspace"), "fn w15"));
        row(nodes);
      });
    }
    row([
      key("page", st.page === "letters" ? "123" : "abc", st.page === "letters" ? t("osk_symbols") : t("osk_letters"), "fn w15"),
      key("c:,", ","), key("space", " ", t("osk_space"), "wide"), key("c:.", "."), key("enter", "↵", t("osk_enter"), "primary w15")
    ]);
    return wrap;
  }

  // build draws the whole pad; paint updates what a key press changes without redrawing the keys.
  function build() {
    if (!st) return;
    var old = box;
    box = mk("div", "osk osk-" + st.mode);
    box.id = "osk";
    box.setAttribute("data-mode", st.mode);
    box.setAttribute("role", "group");
    box.setAttribute("aria-label", title());
    var bar = mk("div", "osk-bar");
    var read = mk("div", "osk-read"); read.id = "osk-read";
    var label = mk("span", "osk-label"); label.id = "osk-label";
    var value = mk("span", "osk-value"); value.id = "osk-value";
    var note = mk("span", "osk-note"); note.id = "osk-note";
    read.appendChild(label); read.appendChild(value); read.appendChild(note);
    bar.appendChild(read);
    bar.appendChild(key("hide", "⌄", t("osk_hide"), "fn osk-close"));
    box.appendChild(bar);
    var p = pad(); p.id = "osk-pad";
    box.appendChild(p);
    if (old && old.parentNode) old.parentNode.replaceChild(box, old); else document.body.appendChild(box);
    paint();
  }

  function paint() {
    if (!st || !box) return;
    var s = st, lim = s.lim;
    box.querySelector("#osk-label").textContent = s.label || title();
    var v = box.querySelector("#osk-value");
    var shown = s.masked ? "•".repeat(Array.from(s.buf).length) : s.mode === "text" ? Array.from(s.buf).slice(-60).join("") : s.buf;
    v.textContent = shown || " ";
    if (lim.unit && s.buf !== "") { var u = mk("span", "osk-unit", " " + lim.unit); v.appendChild(u); }
    v.classList.toggle("empty", s.buf === "");
    var range = "";
    if (s.note) range = s.note;
    else if (s.mode === "number") {
      if (lim.min !== null && lim.max !== null) range = fill(t("osk_range"), { min: lim.min, max: lim.max });
      else if (lim.min !== null) range = fill(t("osk_from"), { min: lim.min });
      else if (lim.max !== null) range = fill(t("osk_up_to"), { max: lim.max });
    }
    var n = box.querySelector("#osk-note");
    n.textContent = range; n.hidden = range === "";
    if (s.note) n.setAttribute("role", "alert"); else n.removeAttribute("role");
    var r = box.querySelector("#osk-read");
    r.classList.toggle("picked", s.replace && s.buf !== "");
    r.classList.toggle("bad", !!s.note);
  }

  // ---- listening ------------------------------------------------------------------------------------------------------

  // A key acts on the press, not the lift, and keeps the field's focus. Backspace repeats while it is held.
  function onPadDown(e) {
    if (!box || !box.contains(e.target)) return;
    e.preventDefault();
    var b = e.target.closest("[data-osk-key]");
    if (!b || b.classList.contains("off")) return;
    var id = b.getAttribute("data-osk-key");
    fire(id);
    if (id === "back" && st) {
      stopRepeat();
      repeat = setTimeout(function () { repeat = setInterval(function () { fire("back"); }, 70); }, 420);
    }
  }

  document.addEventListener("pointerdown", function (e) {
    lastPointer = e.pointerType === "touch" ? "touch" : e.pointerType === "pen" ? "pen" : "mouse";
    lastPointerAt = Date.now();
    pressing = true;
    var lab0 = e.target.closest && e.target.closest("label");
    downOnField = !!((box && box.contains(e.target)) || fieldOf(e.target) || (lab0 && lab0.control));
    if (box && box.contains(e.target)) { onPadDown(e); return; }
    var el = fieldOf(e.target);
    if (!el) return;
    dismissed.delete(el);
    var m = K.modeOf(el);
    if (m && K.wants(m, env())) quiet(el);
  }, true);
  document.addEventListener("mousedown", function (e) { if (box && box.contains(e.target)) e.preventDefault(); }, true);
  function lift() { setTimeout(function () { pressing = false; }, 0); }
  document.addEventListener("pointerup", lift, true);
  document.addEventListener("pointercancel", lift, true);
  document.addEventListener("click", lift, true);
  document.addEventListener("pointerup", stopRepeat, true);
  document.addEventListener("pointercancel", stopRepeat, true);
  document.addEventListener("focusin", function (e) {
    if (box && box.contains(e.target)) return;
    var el = fieldOf(e.target);
    if (!el) { if (st) setTimeout(check, 0); return; }
    consider(el, "focus");
  }, true);
  document.addEventListener("click", function (e) {
    if (box && box.contains(e.target)) {
      // Enter or Space on a key that has focus, which has no press to act on.
      var b = e.target.closest && e.target.closest("[data-osk-key]");
      if (b && e.detail === 0 && !b.classList.contains("off")) fire(b.getAttribute("data-osk-key"));
      return;
    }
    var el = fieldOf(e.target);
    if (!st) { if (el && document.activeElement === el) consider(el, "click"); return; }
    if (el || downOnField) return;
    var lab = e.target.closest && e.target.closest("label");
    if (lab && lab.control === st.el) return;
    close(true);
  }, true);
  document.addEventListener("input", function (e) {
    if (internal || !st || e.target !== st.el) return;
    st.buf = st.el.value; st.replace = false; st.note = "";
    paint();
  }, true);
  document.addEventListener("change", function (e) { if (st && e.target === st.el) st.committed = st.el.value; }, true);
  document.addEventListener("keydown", function (e) {
    if (!st) return;
    if (e.key === "Escape") { e.preventDefault(); var el = st.el; close(true); if (el.isConnected) el.focus(); return; }
    if (e.isTrusted && e.target === st.el && e.key === "Enter" && st.el.tagName === "INPUT") setTimeout(function () { close(true); }, 0);
  }, true);
  window.addEventListener("resize", function () { if (st) reveal(); });
  if (window.visualViewport) window.visualViewport.addEventListener("resize", function () { if (st) reveal(); });
  // A language change redraws the pad's words.
  document.addEventListener("glass-lang", function () { if (st) build(); });
  // A screen that clears a field after a refusal and wants the next try to start with the pad up asks for it as a tap would.
  document.addEventListener("hl-osk-show", function (e) {
    var el = fieldOf(e.detail);
    if (!el) return;
    dismissed.delete(el);
    consider(el, "focus");
  });

  // The page's own choice of keyboard, in the top bar beside the language: Automatic, Always or Off, kept for this screen.
  function choice() {
    var sel = document.getElementById("keys");
    if (!sel) return;
    function words() {
      var cur = K.settingFrom(location.search, stored());
      sel.title = t("osk_keyboard");
      sel.setAttribute("aria-label", t("osk_keyboard"));
      sel.textContent = "";
      [["auto", "osk_mode_auto"], ["always", "osk_mode_always"], ["off", "osk_mode_off"]].forEach(function (o) {
        var opt = mk("option", "", t(o[1])); opt.value = o[0]; if (o[0] === cur.setting) opt.selected = true; sel.appendChild(opt);
      });
      sel.disabled = cur.fromAddress;
      if (cur.fromAddress) sel.title = fill(t("osk_set_by_address"), { value: cur.setting });
    }
    sel.addEventListener("change", function () { try { localStorage.setItem(STORE, sel.value); } catch (e) { /* a browser that keeps nothing keeps the default */ } });
    document.addEventListener("glass-lang", words);
    words();
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", choice); else choice();
})();
