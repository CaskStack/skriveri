/*
 * Skriveri forms: the script that makes a form on the public site nicer.
 *
 * Plain JavaScript, no dependencies, no build step. Everything works without
 * it. It
 *   - shows and hides fields and sections by their conditions as the visitor
 *     types (a hidden field gets the hidden attribute and is disabled, so it
 *     is not posted),
 *   - turns the numbered selects of a ranking into a list with move buttons,
 *     posting the options in the order shown,
 *   - draws the radios of a rating as stars,
 *   - focuses the error summary after a failed submission.
 *
 * The conditions are those of the form file (data-skriveri-if holds a
 * Conditions as JSON) and mean what content.ConditionRule says they mean.
 * The server decides in the end: it ignores what a condition hides.
 */
(function () {
  'use strict';
  if (window.skriveriForms) return;

  /* ---- conditions: the operators of content.ConditionRule ---- */

  function isList(v) { return Array.isArray(v); }

  function scalarOf(v) {
    if (v === undefined || v === null) return '';
    if (typeof v === 'boolean' || typeof v === 'number') return v;
    return String(v);
  }

  // numberText reads plain decimal text as a number, or returns null.
  function numberText(s) {
    s = s.trim();
    if (s === '' || /[^0-9+\-.eE]/.test(s)) return null;
    var n = Number(s);
    return isFinite(n) ? n : null;
  }

  function scalarsEqual(a, b) {
    var n;
    switch (typeof a) {
      case 'string':
        if (typeof b === 'string') return a === b;
        if (typeof b === 'boolean') return a === String(b);
        if (typeof b === 'number') { n = numberText(a); return n !== null && n === b; }
        return false;
      case 'boolean':
        if (typeof b === 'boolean') return a === b;
        if (typeof b === 'string') return b === String(a);
        return false;
      case 'number':
        if (typeof b === 'number') return a === b;
        if (typeof b === 'string') { n = numberText(b); return n !== null && n === a; }
        return false;
    }
    return false;
  }

  function anyItemEquals(items, v) {
    var sv = scalarOf(v);
    return items.some(function (it) { return scalarsEqual(scalarOf(it), sv); });
  }

  function everyItemIn(xs, ys) {
    return xs.every(function (x) { return anyItemEquals(ys, x); });
  }

  function valuesEqual(a, b) {
    var aList = isList(a), bList = isList(b);
    if (aList && bList) return everyItemIn(a, b) && everyItemIn(b, a);
    if (aList) return a.length === 1 && scalarsEqual(scalarOf(a[0]), scalarOf(b));
    if (bList) return b.length === 1 && scalarsEqual(scalarOf(a), scalarOf(b[0]));
    return scalarsEqual(scalarOf(a), scalarOf(b));
  }

  function scalarText(s) { return String(s); }

  function valueContains(v, needle) {
    var needles = isList(needle) ? needle : [needle];
    var listed = isList(v);
    return needles.every(function (n) {
      if (isList(n)) return false;
      if (listed) return anyItemEquals(v, n);
      return scalarText(scalarOf(v)).indexOf(scalarText(scalarOf(n))) !== -1;
    });
  }

  function valueOneOf(v, choices) {
    var options = isList(choices) ? choices : [choices];
    if (isList(v)) return v.some(function (it) { return anyItemEquals(options, it); });
    return anyItemEquals(options, v);
  }

  function numeric(s) {
    if (typeof s === 'number') return s;
    if (typeof s === 'string') return numberText(s);
    return null;
  }

  // compare returns -1, 0, or 1, or null when the values cannot be ordered.
  function compare(v, rule) {
    if (isList(v) || isList(rule)) return null;
    var a = scalarOf(v), b = scalarOf(rule);
    if (a === '' || typeof a === 'boolean' || typeof b === 'boolean') return null;
    var x = numeric(a), y = numeric(b);
    if (x !== null && y !== null) return x < y ? -1 : x > y ? 1 : 0;
    if (typeof a === 'string' && typeof b === 'string') return a < b ? -1 : a > b ? 1 : 0;
    return null;
  }

  function isEmpty(v) {
    return v === undefined || v === null || v === '' || (isList(v) && v.length === 0);
  }

  function ruleMet(rule, data) {
    var v = data[rule.field], c;
    switch (rule.is) {
      case 'empty': return isEmpty(v);
      case 'not_empty': return !isEmpty(v);
      case 'equals': return valuesEqual(v, rule.value);
      case 'not': return !valuesEqual(v, rule.value);
      case 'contains': return valueContains(v, rule.value);
      case 'not_contains': return !valueContains(v, rule.value);
      case 'greater_than': c = compare(v, rule.value); return c !== null && c > 0;
      case 'less_than': c = compare(v, rule.value); return c !== null && c < 0;
      case 'one_of': return valueOneOf(v, rule.value);
    }
    return false;
  }

  function conditionsMet(cond, data) {
    if (!cond || !cond.rules || cond.rules.length === 0) return true;
    if (cond.match === 'any') return cond.rules.some(function (r) { return ruleMet(r, data); });
    return cond.rules.every(function (r) { return ruleMet(r, data); });
  }

  /* ---- reading a field's value, as the server's FormData would ---- */

  function checkedValues(controls) {
    var out = [];
    controls.forEach(function (c) { if (c.checked) out.push(c.value); });
    return out;
  }

  function rankingValues(el) {
    var hidden = el.querySelectorAll('input[type=hidden]');
    if (hidden.length) {
      return Array.prototype.map.call(hidden, function (h) { return h.value; });
    }
    var items = [];
    el.querySelectorAll('select[data-skriveri-rank]').forEach(function (s) {
      var parts = s.value.split(':');
      var pos = parseInt(parts[0], 10);
      if (s.value !== '' && pos >= 1) items.push({ pos: pos, value: s.getAttribute('data-skriveri-rank') });
    });
    items.sort(function (a, b) { return a.pos - b.pos; });
    return items.map(function (i) { return i.value; });
  }

  // read returns the value of the field in el, or undefined for none.
  function read(el) {
    var type = el.getAttribute('data-skriveri-type');
    var controls = el.querySelectorAll('input,select,textarea');
    var list;
    switch (type) {
      case 'toggle':
        return controls.length ? controls[0].checked : false;
      case 'yes_no':
        list = checkedValues(controls);
        return list.length ? list[0] === 'yes' : undefined;
      case 'ranking':
        list = rankingValues(el);
        return list.length ? list : undefined;
      case 'upload':
        list = controls.length && controls[0].files
          ? Array.prototype.map.call(controls[0].files, function (f) { return f.name; }) : [];
        return list.length ? list : undefined;
    }
    if (!controls.length) return undefined;
    var first = controls[0];
    if (first.type === 'checkbox') {
      list = checkedValues(controls);
      return list.length ? list : undefined;
    }
    if (first.type === 'radio') {
      list = checkedValues(controls);
      return list.length ? list[0] : undefined;
    }
    return first.value === '' ? undefined : first.value;
  }

  /* ---- showing and hiding ---- */

  var parsed = new WeakMap();

  function conditionOf(el) {
    if (!parsed.has(el)) {
      var cond = null;
      try { cond = JSON.parse(el.getAttribute('data-skriveri-if')); } catch (e) { cond = null; }
      parsed.set(el, cond);
    }
    return parsed.get(el);
  }

  function setHidden(el, hidden) {
    el.hidden = hidden;
    if (hidden) el.setAttribute('data-skriveri-hidden', '');
    else el.removeAttribute('data-skriveri-hidden');
    el.querySelectorAll('input,select,textarea,button').forEach(function (c) {
      if (hidden) {
        if (!c.disabled) { c.disabled = true; c.setAttribute('data-skriveri-disabled', ''); }
      } else if (c.hasAttribute('data-skriveri-disabled')) {
        c.disabled = false;
        c.removeAttribute('data-skriveri-disabled');
      }
    });
  }

  // applyConditions walks the form in order, as the server does: a hidden
  // field's value counts for nothing, and a condition sees only what is above.
  function applyConditions(form) {
    var values = {};
    form.querySelectorAll('[data-skriveri-if],[data-skriveri-field]').forEach(function (el) {
      var parent = el.parentElement;
      var hidden = !!(parent && parent.closest('[data-skriveri-hidden]'));
      if (!hidden && el.hasAttribute('data-skriveri-if')) {
        hidden = !conditionsMet(conditionOf(el), values);
      }
      setHidden(el, hidden);
      if (!hidden && el.hasAttribute('data-skriveri-field')) {
        var v = read(el);
        if (v !== undefined) values[el.getAttribute('data-skriveri-field')] = v;
      }
    });
  }

  /* ---- ranking ---- */

  function say(box, text) {
    var live = box.querySelector('[data-skriveri-live]');
    if (live) live.textContent = text;
  }

  function enhanceRanking(box, onChange) {
    if (box.hasAttribute('data-skriveri-enhanced')) return;
    var name = box.getAttribute('data-skriveri-name');
    var selects = Array.prototype.slice.call(box.querySelectorAll('select[data-skriveri-rank]'));
    if (!selects.length || !name) return;
    var items = selects.map(function (s, i) {
      var row = s.closest('.skriveri-form__rank-item');
      var label = row.querySelector('label');
      var pos = parseInt(s.value.split(':')[0], 10);
      return { select: s, row: row, value: s.getAttribute('data-skriveri-rank'),
        label: label ? label.textContent : s.getAttribute('data-skriveri-rank'),
        pos: s.value !== '' && pos >= 1 ? pos : 0, index: i };
    });
    var seen = {}, complete = items.every(function (it) {
      if (!it.pos || seen[it.pos]) return false;
      seen[it.pos] = true;
      return true;
    });
    if (complete) items.sort(function (a, b) { return a.pos - b.pos; });

    var list = document.createElement('ol');
    list.className = 'skriveri-form__rank-list';
    list.tabIndex = -1;
    // A link in the error summary targets the first select.
    list.id = selects[0].id;
    selects[0].removeAttribute('id');
    var live = document.createElement('div');
    live.setAttribute('data-skriveri-live', '');
    live.setAttribute('role', 'status');
    live.setAttribute('aria-live', 'polite');
    live.className = 'skriveri-form__sr';

    function refresh() {
      var rows = list.children;
      for (var i = 0; i < rows.length; i++) {
        rows[i].querySelector('.skriveri-form__rank-up').disabled = i === 0;
        rows[i].querySelector('.skriveri-form__rank-down').disabled = i === rows.length - 1;
      }
    }

    function move(li, by, which) {
      var sibling = by < 0 ? li.previousElementSibling : li.nextElementSibling;
      if (!sibling) return;
      if (by < 0) list.insertBefore(li, sibling); else list.insertBefore(sibling, li);
      refresh();
      var button = li.querySelector(which);
      if (button.disabled) button = li.querySelector(which === '.skriveri-form__rank-up' ? '.skriveri-form__rank-down' : '.skriveri-form__rank-up');
      button.focus();
      var pos = Array.prototype.indexOf.call(list.children, li) + 1;
      say(box, li.getAttribute('data-label') + ' moved to position ' + pos + ' of ' + list.children.length);
      onChange();
    }

    function button(cls, text, label) {
      var b = document.createElement('button');
      b.type = 'button';
      b.className = cls;
      b.textContent = text;
      b.setAttribute('aria-label', label);
      return b;
    }

    items.forEach(function (it) {
      var li = document.createElement('li');
      li.className = 'skriveri-form__rank-option';
      li.setAttribute('data-label', it.label);
      var text = document.createElement('span');
      text.className = 'skriveri-form__rank-label';
      text.textContent = it.label;
      var hidden = document.createElement('input');
      hidden.type = 'hidden';
      hidden.name = name;
      hidden.value = it.value;
      var up = button('skriveri-form__rank-up', 'Move up', 'Move ' + it.label + ' up');
      var down = button('skriveri-form__rank-down', 'Move down', 'Move ' + it.label + ' down');
      up.addEventListener('click', function () { move(li, -1, '.skriveri-form__rank-up'); });
      down.addEventListener('click', function () { move(li, 1, '.skriveri-form__rank-down'); });
      li.appendChild(text);
      li.appendChild(document.createTextNode(' '));
      li.appendChild(up);
      li.appendChild(document.createTextNode(' '));
      li.appendChild(down);
      li.appendChild(hidden);
      list.appendChild(li);
      // The numbered selects are not posted with the list.
      it.select.disabled = true;
      it.row.hidden = true;
    });
    box.appendChild(list);
    box.appendChild(live);
    box.setAttribute('data-skriveri-enhanced', '');
    refresh();
  }

  /* ---- stars ---- */

  var css = [
    '.skriveri-form__sr{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}',
    '.skriveri-form__rank-list{padding-left:1.5em}',
    '.skriveri-form__rating--stars{display:inline-flex}',
    '.skriveri-form__rating--stars .skriveri-form__rating-option{position:relative;display:inline-block;width:1.5em;height:1.5em}',
    '.skriveri-form__rating--stars input{position:absolute;inset:0;width:100%;height:100%;margin:0;opacity:0;cursor:pointer}',
    '.skriveri-form__rating--stars label{position:absolute;inset:0;font-size:0;line-height:1;pointer-events:none}',
    '.skriveri-form__rating--stars label::before{content:"\\2606";font-size:1.5rem;line-height:1.5rem}',
    '.skriveri-form__rating--stars .is-on label::before{content:"\\2605";color:#d99a00}',
    '.skriveri-form__rating--stars input:focus-visible+label{outline:2px solid currentColor;outline-offset:2px}'
  ].join('\n');

  function addStyles() {
    if (document.querySelector('style[data-skriveri-form]')) return;
    try {
      if (window.CSSStyleSheet && document.adoptedStyleSheets !== undefined) {
        var sheet = new CSSStyleSheet();
        sheet.replaceSync(css);
        document.adoptedStyleSheets = document.adoptedStyleSheets.concat([sheet]);
        return;
      }
    } catch (e) { /* fall back to a style element */ }
    var style = document.createElement('style');
    style.setAttribute('data-skriveri-form', '');
    style.textContent = css;
    document.head.appendChild(style);
  }

  function enhanceRating(box) {
    if (box.hasAttribute('data-skriveri-enhanced')) return;
    var options = Array.prototype.slice.call(box.querySelectorAll('.skriveri-form__rating-option'));
    if (!options.length) return;
    box.classList.add('skriveri-form__rating--stars');
    box.setAttribute('data-skriveri-enhanced', '');
    function paint(upTo) {
      options.forEach(function (o, i) { o.classList.toggle('is-on', i < upTo); });
    }
    function checkedIndex() {
      for (var i = options.length - 1; i >= 0; i--) {
        if (options[i].querySelector('input').checked) return i + 1;
      }
      return 0;
    }
    options.forEach(function (o, i) {
      o.addEventListener('mouseenter', function () { paint(i + 1); });
    });
    box.addEventListener('mouseleave', function () { paint(checkedIndex()); });
    box.addEventListener('change', function () { paint(checkedIndex()); });
    paint(checkedIndex());
  }

  /* ---- starting ---- */

  function init(form) {
    if (form.hasAttribute('data-skriveri-ready')) return;
    form.setAttribute('data-skriveri-ready', '');
    var needsStyles = false;
    var update = function () { applyConditions(form); };
    form.querySelectorAll('[data-skriveri-ranking]').forEach(function (box) {
      needsStyles = true;
      enhanceRanking(box, update);
    });
    form.querySelectorAll('[data-skriveri-rating]').forEach(function (box) {
      needsStyles = true;
      enhanceRating(box);
    });
    if (needsStyles) addStyles();
    form.addEventListener('input', update);
    form.addEventListener('change', update);
    update();
    var errors = form.querySelector('[data-skriveri-errors]');
    if (errors) focusSummary(errors);
  }

  // focusSummary puts focus on the error summary. The browser's jump to the
  // form's #fragment, which the redirect back carries, takes focus away once
  // the page has loaded, so it is asked again then.
  function focusSummary(el) {
    var focus = function () { if (document.activeElement !== el) el.focus(); };
    focus();
    if (document.readyState !== 'complete') {
      window.addEventListener('load', function () { focus(); setTimeout(focus, 0); });
    }
  }

  function initAll(root) {
    (root || document).querySelectorAll('form[data-skriveri-form]').forEach(init);
  }

  window.skriveriForms = { init: initAll };
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', function () { initAll(); });
  else initAll();
})();
