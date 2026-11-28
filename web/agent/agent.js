/* mobdev agent: captura console, erros e rede e envia para o mobdev via WebSocket.
 * Regra de ouro: nada aqui pode quebrar a página. Todo hook fica em try/catch
 * e sempre chama o comportamento original. */
(function () {
  'use strict';
  if (window.__mobdev) return;

  var MAX_BUFFER = 500;
  var MAX_EVENT_BYTES = 8192;
  var MAX_DEPTH = 4;
  var MAX_MESSAGE = 2000;

  var state = { ws: null, open: false, buffer: [], backoff: 1000, key: '', deviceId: '' };
  window.__mobdev = { version: 1, state: state };

  function safe(fn) {
    return function () {
      try { return fn.apply(this, arguments); } catch (e) { /* nunca propaga */ }
    };
  }

  // ---------- identificação ----------

  try {
    var src = (document.currentScript && document.currentScript.src) || '';
    if (!src) {
      var s = document.querySelector('script[src*="/__mobdev/agent.js"]');
      src = s ? s.src : '';
    }
    var m = /[?&]k=([^&]*)/.exec(src);
    state.key = m ? decodeURIComponent(m[1]) : '';
  } catch (e) { /* sem key o hub recusa a conexão, a página segue normal */ }

  function randomId() {
    var hex = '';
    for (var i = 0; i < 8; i++) hex += Math.floor(Math.random() * 16).toString(16);
    return 'd_' + hex;
  }
  try {
    state.deviceId = localStorage.getItem('__mobdev_device') || '';
    if (!state.deviceId) {
      state.deviceId = randomId();
      localStorage.setItem('__mobdev_device', state.deviceId);
    }
  } catch (e) {
    state.deviceId = state.deviceId || randomId();
  }

  // ---------- serialização segura ----------

  function describeNode(n) {
    try {
      if (n.nodeType === 1) {
        var s = '<' + n.tagName.toLowerCase();
        if (n.id) s += '#' + n.id;
        if (typeof n.className === 'string' && n.className.trim()) s += '.' + n.className.trim().split(/\s+/).join('.');
        return s + '>';
      }
      if (n.nodeType === 3) return '#text "' + String(n.nodeValue).slice(0, 80) + '"';
      if (n.nodeType === 9) return '#document';
      return '[Node ' + n.nodeName + ']';
    } catch (e) { return '[Node]'; }
  }

  function serialize(value, depth, seen) {
    if (value === null || value === undefined) return value === null ? null : '[undefined]';
    var t = typeof value;
    if (t === 'string' || t === 'boolean') return value;
    if (t === 'number') return isFinite(value) ? value : String(value);
    if (t === 'bigint') return value.toString() + 'n';
    if (t === 'symbol') return value.toString();
    if (t === 'function') return '[Function ' + (value.name || 'anonymous') + ']';
    if (value instanceof Error) {
      return { name: value.name, message: value.message, stack: value.stack ? String(value.stack) : undefined };
    }
    if (typeof Node !== 'undefined' && value instanceof Node) return describeNode(value);
    if (typeof Window !== 'undefined' && value instanceof Window) return '[Window]';
    if (seen.indexOf(value) !== -1) return '[Circular]';
    if (depth >= MAX_DEPTH) return Array.isArray(value) ? '[Array(' + value.length + ')]' : '[Object]';
    seen.push(value);
    var out;
    try {
      if (Array.isArray(value)) {
        out = [];
        for (var i = 0; i < value.length && i < 100; i++) out.push(serialize(value[i], depth + 1, seen));
        if (value.length > 100) out.push('[+' + (value.length - 100) + ' itens]');
      } else if (value instanceof Map || value instanceof Set) {
        out = { __type: value instanceof Map ? 'Map' : 'Set', entries: serialize(Array.from(value), depth + 1, seen) };
      } else if (value instanceof Date) {
        out = isNaN(value) ? 'Invalid Date' : value.toISOString();
      } else {
        out = {};
        var keys = Object.keys(value);
        for (var k = 0; k < keys.length && k < 100; k++) {
          var v;
          try { v = value[keys[k]]; } catch (e) { v = '[Getter falhou]'; }
          out[keys[k]] = serialize(v, depth + 1, seen);
        }
        if (keys.length > 100) out.__more = keys.length - 100;
      }
    } finally {
      seen.pop();
    }
    return out;
  }

  function formatArg(a) {
    if (typeof a === 'string') return a;
    if (a instanceof Error) return a.name + ': ' + a.message;
    try {
      var s = JSON.stringify(serialize(a, 0, []));
      return s === undefined ? String(a) : s;
    } catch (e) { return String(a); }
  }

  function fit(evt) {
    var s;
    try { s = JSON.stringify(evt); } catch (e) { evt.args = ['[não serializável]']; s = JSON.stringify(evt); }
    if (s.length <= MAX_EVENT_BYTES) return s;
    evt.extra = evt.extra || {};
    evt.extra.truncated = true;
    if (evt.message && evt.message.length > MAX_MESSAGE) evt.message = evt.message.slice(0, MAX_MESSAGE) + '…';
    if (evt.stack && evt.stack.length > 3000) evt.stack = evt.stack.slice(0, 3000) + '…';
    if (evt.args) {
      var room = MAX_EVENT_BYTES - JSON.stringify(Object.assign({}, evt, { args: [] })).length - 64;
      evt.args = [JSON.stringify(evt.args).slice(0, Math.max(room, 0)) + '…[truncado]'];
    }
    s = JSON.stringify(evt);
    if (s.length <= MAX_EVENT_BYTES) return s;
    return JSON.stringify({
      type: evt.type, level: evt.level, message: String(evt.message || '').slice(0, 1000),
      ts: evt.ts, pageUrl: String(evt.pageUrl || '').slice(0, 1000), extra: { truncated: true }
    });
  }

  // ---------- transporte ----------

  function send(evt) {
    evt.ts = new Date().toISOString();
    evt.pageUrl = location.href;
    var s = fit(evt);
    if (state.open) {
      try { state.ws.send(s); return; } catch (e) { /* cai no buffer */ }
    }
    state.buffer.push(s);
    if (state.buffer.length > MAX_BUFFER) state.buffer.shift();
  }

  function hello() {
    var sa = {};
    try {
      // Lê env(safe-area-inset-*) aplicando como padding num elemento invisível.
      var probe = document.createElement('div');
      probe.style.cssText = 'position:fixed;visibility:hidden;pointer-events:none;' +
        'padding:env(safe-area-inset-top) env(safe-area-inset-right) env(safe-area-inset-bottom) env(safe-area-inset-left)';
      document.documentElement.appendChild(probe);
      var cs = getComputedStyle(probe);
      sa = { top: cs.paddingTop, right: cs.paddingRight, bottom: cs.paddingBottom, left: cs.paddingLeft };
      probe.remove();
    } catch (e) { /* opcional */ }
    return {
      type: 'hello',
      extra: {
        userAgent: navigator.userAgent,
        viewport: { width: window.innerWidth, height: window.innerHeight },
        devicePixelRatio: window.devicePixelRatio,
        isSecureContext: window.isSecureContext === true,
        language: navigator.language,
        standalone: navigator.standalone === true ||
          (window.matchMedia && window.matchMedia('(display-mode: standalone)').matches),
        safeArea: sa
      }
    };
  }

  // ---------- comandos (só chegam do mobdev, pela API de controle local) ----------

  var MAX_RESULT = 65536;
  function find(selector) {
    if (!selector) throw new Error('selector obrigatório');
    var el = document.querySelector(selector);
    if (!el) throw new Error('nenhum elemento para o seletor ' + selector);
    return el;
  }

  function rectOf(el) {
    var r = el.getBoundingClientRect();
    return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height) };
  }

  var SKIP = { SCRIPT: 1, STYLE: 1, NOSCRIPT: 1, TEMPLATE: 1, LINK: 1, META: 1 };
  var ATTRS = ['href', 'type', 'role', 'aria-label', 'disabled', 'name', 'placeholder'];
  var INTERACTIVE = /^(A|BUTTON|INPUT|SELECT|TEXTAREA|LABEL|SUMMARY)$/;

  // Seletor curto e estável: #id quando houver, senão caminho com :nth-of-type até um ancestral com id.
  function selectorOf(el) {
    var parts = [];
    while (el && el.nodeType === 1 && el !== document.documentElement) {
      if (el.id && /^[A-Za-z][\w-]*$/.test(el.id)) { parts.unshift('#' + el.id); break; }
      var tag = el.tagName.toLowerCase(), i = 1, sib = el;
      while ((sib = sib.previousElementSibling)) if (sib.tagName === el.tagName) i++;
      parts.unshift(tag + ':nth-of-type(' + i + ')');
      el = el.parentElement;
    }
    return parts.join(' > ');
  }

  function snapshot(el, depth, maxDepth) {
    var r = el.getBoundingClientRect(), cs = getComputedStyle(el);
    var n = { tag: el.tagName.toLowerCase() };
    if (el.id) n.id = el.id;
    if (typeof el.className === 'string' && el.className.trim()) n.classes = el.className.trim().split(/\s+/);
    var text = '';
    for (var c = el.firstChild; c; c = c.nextSibling) if (c.nodeType === 3) text += c.nodeValue;
    text = text.replace(/\s+/g, ' ').trim();
    if (!text && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA')) text = el.value || '';
    if (text) n.text = text.slice(0, 80);
    var attrs = null;
    for (var a = 0; a < ATTRS.length; a++) {
      if (el.hasAttribute(ATTRS[a])) (attrs = attrs || {})[ATTRS[a]] = el.getAttribute(ATTRS[a]).slice(0, 200);
    }
    if (attrs) n.attrs = attrs;
    n.rect = { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height) };
    n.visible = cs.display !== 'none' && cs.visibility !== 'hidden' && cs.opacity !== '0' && r.width > 0 && r.height > 0;
    if (INTERACTIVE.test(el.tagName) || el.hasAttribute('onclick') || el.getAttribute('role') === 'button') n.selector = selectorOf(el);
    var kids = [];
    for (var k = el.firstElementChild; k; k = k.nextElementSibling) if (!SKIP[k.tagName]) kids.push(k);
    if (kids.length && el.tagName !== 'svg') {
      if (depth + 1 >= maxDepth) n.childCount = kids.length;
      else n.children = kids.map(function (k) { return snapshot(k, depth + 1, maxDepth); });
    }
    return n;
  }

  function later(fn) { setTimeout(function () { try { fn(); } catch (e) { /* ignora */ } }, 50); }

  var commands = {
    ping: function () { return 'pong'; },

    // Responde antes de recarregar; o mobdev espera o próximo hello para confirmar.
    reload: function (p) {
      var clear = Promise.resolve();
      if (p.hard) {
        // Não dá para limpar o cache HTTP via JS; limpamos CacheStorage e service workers.
        try {
          var jobs = [];
          if (window.caches) jobs.push(caches.keys().then(function (ks) { return Promise.all(ks.map(function (k) { return caches.delete(k); })); }));
          if (navigator.serviceWorker && navigator.serviceWorker.getRegistrations) {
            jobs.push(navigator.serviceWorker.getRegistrations().then(function (rs) { return Promise.all(rs.map(function (r) { return r.unregister(); })); }));
          }
          clear = Promise.all(jobs).catch(function () {});
        } catch (e) { /* segue sem limpar */ }
      }
      return clear.then(function () {
        later(function () { location.reload(); });
        return { reloading: true, hard: !!p.hard };
      });
    },

    // Só chega aqui se a sessão foi iniciada com --allow-eval (checado no mobdev).
    eval: function (p) {
      var code = String(p.code || '');
      var blocked = function (e) {
        return e instanceof EvalError || /unsafe-eval|Content Security Policy/i.test(String(e && e.message));
      };
      var cspError = new Error("o Content-Security-Policy da página bloqueia eval (falta 'unsafe-eval' em script-src)");
      var fn;
      try {
        fn = new Function('return (' + code + '\n)'); // expressão: devolve o valor
      } catch (e) {
        if (blocked(e)) throw cspError;
        try { fn = new Function(code); } catch (e2) { throw blocked(e2) ? cspError : e2; } // bloco com return
      }
      return Promise.resolve(fn.call(window)).then(function (v) { return serialize(v, 0, []); });
    },

    dom_snapshot: function (p) {
      var root = document.querySelector(p.selector || 'body');
      if (!root) throw new Error('nenhum elemento para o seletor ' + (p.selector || 'body'));
      var depth = Math.max(1, Math.min(Number(p.maxDepth) || 6, 20));
      for (; depth >= 1; depth--) {
        var tree = snapshot(root, 0, depth);
        var s = JSON.stringify(tree);
        if (s.length <= MAX_RESULT - 2048) {
          return { selector: p.selector || 'body', maxDepth: depth, truncated: depth < (Number(p.maxDepth) || 6), tree: tree,
            viewport: { width: innerWidth, height: innerHeight, scrollX: Math.round(scrollX), scrollY: Math.round(scrollY) } };
        }
      }
      throw new Error('snapshot maior que 64 KB mesmo com profundidade 1; use um seletor mais específico');
    },

    get_computed: function (p) {
      var el = find(p.selector);
      var props = p.properties && p.properties.length ? p.properties : ['display', 'visibility', 'opacity', 'position',
        'width', 'height', 'margin', 'padding', 'box-sizing', 'overflow', 'z-index', 'font-size', 'line-height', 'color', 'background-color'];
      var cs = getComputedStyle(el), styles = {};
      for (var i = 0; i < props.length; i++) styles[props[i]] = cs.getPropertyValue(props[i]);
      var r = el.getBoundingClientRect();
      return {
        selector: p.selector, element: describeNode(el), styles: styles,
        rect: { x: r.x, y: r.y, width: r.width, height: r.height, top: r.top, right: r.right, bottom: r.bottom, left: r.left },
        viewport: { width: innerWidth, height: innerHeight }
      };
    },

    // Eventos sintéticos: não reproduzem gestos reais, teclado virtual nem prompts de permissão.
    interact: function (p) {
      var action = p.action;
      if (action === 'scroll' && (!p.selector || p.selector === 'window')) {
        window.scrollBy(0, Number(p.text) || innerHeight);
        return { scrollY: Math.round(scrollY) };
      }
      var el = find(p.selector);
      if (action === 'scroll') {
        el.scrollIntoView({ block: 'center' });
        return { element: describeNode(el), rect: rectOf(el) };
      }
      if (action === 'click') {
        el.scrollIntoView({ block: 'center' });
        if (el.focus) el.focus();
        var opts = { bubbles: true, cancelable: true, view: window };
        ['pointerdown', 'mousedown', 'pointerup', 'mouseup'].forEach(function (t) {
          var E = t.indexOf('pointer') === 0 && window.PointerEvent ? PointerEvent : MouseEvent;
          el.dispatchEvent(new E(t, opts));
        });
        el.click();
        return { clicked: describeNode(el) };
      }
      if (action === 'type') {
        var text = String(p.text == null ? '' : p.text);
        if (!el.isContentEditable && !/^(INPUT|TEXTAREA|SELECT)$/.test(el.tagName)) {
          throw new Error('elemento não editável: ' + describeNode(el));
        }
        if (el.focus) el.focus();
        if (el.isContentEditable) {
          el.textContent = text;
        } else {
          // Setter nativo para frameworks que controlam o value (React).
          var proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype :
            el instanceof HTMLSelectElement ? HTMLSelectElement.prototype : HTMLInputElement.prototype;
          var desc = Object.getOwnPropertyDescriptor(proto, 'value');
          if (desc && desc.set) desc.set.call(el, text); else el.value = text;
        }
        el.dispatchEvent(new Event('input', { bubbles: true }));
        el.dispatchEvent(new Event('change', { bubbles: true }));
        return { element: describeNode(el), value: el.isContentEditable ? el.textContent : el.value };
      }
      throw new Error('action inválida: use click, type ou scroll');
    },

    navigate: function (p) {
      var path = String(p.path || '');
      if (path.charAt(0) !== '/' || path.charAt(1) === '/' || path.charAt(1) === '\\') {
        throw new Error('só caminhos relativos à origem, ex.: /rota');
      }
      var url = new URL(path, location.origin);
      if (url.origin !== location.origin) throw new Error('caminho fora da origem da página');
      later(function () { location.assign(url.href); });
      return { url: url.href };
    }
  };

  function reply(id, ok, value, error) {
    var msg = { type: 'command_result', id: id, ok: ok, ts: new Date().toISOString(), pageUrl: location.href };
    if (ok) msg.value = value; else msg.error = String(error);
    var s;
    try { s = JSON.stringify(msg); } catch (e) { s = null; }
    if (!s) s = JSON.stringify({ type: 'command_result', id: id, ok: false, error: 'resultado não serializável' });
    if (s.length > MAX_RESULT + 1024) {
      s = JSON.stringify({ type: 'command_result', id: id, ok: false, error: 'resultado maior que 64 KB' });
    }
    if (state.open) {
      try { state.ws.send(s); return; } catch (e) { /* cai no buffer */ }
    }
    state.buffer.push(s);
  }

  var onMessage = safe(function (ev) {
    var m = JSON.parse(ev.data);
    if (!m || m.type !== 'command' || !m.id) return;
    var fn = commands[m.name];
    if (!fn) return reply(m.id, false, null, 'comando desconhecido: ' + m.name);
    Promise.resolve()
      .then(function () { return fn(m.payload || {}); })
      .then(function (v) { reply(m.id, true, v === undefined ? null : v); },
        function (e) { reply(m.id, false, null, e && e.message ? e.message : String(e)); });
  });

  var connect = safe(function () {
    if (!window.WebSocket) return;
    var proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    var url = proto + '//' + location.host + '/__mobdev/ws?k=' + encodeURIComponent(state.key) +
      '&d=' + encodeURIComponent(state.deviceId);
    var ws;
    try { ws = new WebSocket(url); } catch (e) { return retry(); }
    state.ws = ws;
    ws.onopen = safe(function () {
      state.open = true;
      state.backoff = 1000;
      var h = hello();
      h.ts = new Date().toISOString();
      h.pageUrl = location.href;
      ws.send(JSON.stringify(h));
      var pending = state.buffer;
      state.buffer = [];
      for (var i = 0; i < pending.length; i++) ws.send(pending[i]);
    });
    ws.onmessage = function (ev) { onMessage(ev); };
    ws.onclose = safe(function () {
      state.open = false;
      state.ws = null;
      retry();
    });
    ws.onerror = function () { /* onclose cuida da reconexão */ };
  });

  function retry() {
    var wait = state.backoff;
    state.backoff = Math.min(state.backoff * 2, 30000);
    setTimeout(connect, wait);
  }

  window.__mobdev.send = safe(send);
  window.__mobdev.serialize = function (v) { return serialize(v, 0, []); };

  // ---------- hooks: console ----------

  ['debug', 'log', 'info', 'warn', 'error'].forEach(function (level) {
    var original = console[level];
    if (typeof original !== 'function') return;
    console[level] = function () {
      var args = arguments;
      try {
        var list = Array.prototype.slice.call(args);
        var evt = {
          type: 'console',
          level: level,
          message: list.map(formatArg).join(' ').slice(0, MAX_MESSAGE),
          args: list.map(function (a) { return serialize(a, 0, []); })
        };
        for (var i = 0; i < list.length; i++) {
          if (list[i] instanceof Error && list[i].stack) { evt.stack = String(list[i].stack); break; }
        }
        send(evt);
      } catch (e) { /* ignora */ }
      return original.apply(this, args);
    };
  });

  // ---------- hooks: erros ----------

  window.addEventListener('error', safe(function (ev) {
    if (ev.target && ev.target !== window && ev.target.tagName) {
      // Falha ao carregar recurso (img, script, link).
      send({
        type: 'network', level: 'error',
        message: 'falha ao carregar ' + ev.target.tagName.toLowerCase() + ': ' + (ev.target.src || ev.target.href || ''),
        extra: { url: ev.target.src || ev.target.href || '', resource: ev.target.tagName.toLowerCase() }
      });
      return;
    }
    var err = ev.error;
    send({
      type: 'error', level: 'error',
      message: (err && err.message) || ev.message || 'Script error',
      stack: err && err.stack ? String(err.stack) : (ev.filename ? '    at ' + ev.filename + ':' + ev.lineno + ':' + ev.colno : undefined),
      extra: { filename: ev.filename, lineno: ev.lineno, colno: ev.colno, name: err && err.name }
    });
  }), true);

  window.addEventListener('unhandledrejection', safe(function (ev) {
    var r = ev.reason;
    send({
      type: 'unhandledrejection', level: 'error',
      message: r instanceof Error ? r.name + ': ' + r.message : formatArg(r),
      stack: r && r.stack ? String(r.stack) : undefined,
      args: [serialize(r, 0, [])]
    });
  }));

  // ---------- hooks: rede (só falhas e status >= 400) ----------

  function isOwn(url) { return String(url).indexOf('/__mobdev/') !== -1; }

  function netEvent(method, url, status, start, error) {
    var ms = Math.round((window.performance ? performance.now() : Date.now()) - start);
    send({
      type: 'network',
      level: error || status >= 500 || status === 0 ? 'error' : 'warn',
      message: method + ' ' + url + ' ' + (error ? 'falhou: ' + error : status),
      extra: { method: method, url: String(url), status: status, durationMs: ms, error: error || undefined }
    });
  }

  function now() { return window.performance ? performance.now() : Date.now(); }

  if (window.fetch) {
    var origFetch = window.fetch;
    window.fetch = function (input, init) {
      var method = 'GET', url = '', start = now();
      try {
        url = typeof input === 'string' ? input : (input && input.url) || String(input);
        method = ((init && init.method) || (input && input.method) || 'GET').toUpperCase();
        url = new URL(url, location.href).href;
      } catch (e) { /* ignora */ }
      var p = origFetch.apply(this, arguments);
      try {
        if (!isOwn(url)) {
          p.then(safe(function (res) {
            if (res.status >= 400) netEvent(method, url, res.status, start);
          }), safe(function (err) {
            netEvent(method, url, 0, start, (err && err.message) || String(err));
          }));
        }
      } catch (e) { /* ignora */ }
      return p;
    };
  }

  if (window.XMLHttpRequest) {
    var XHR = window.XMLHttpRequest.prototype;
    var origOpen = XHR.open, origSend = XHR.send;
    XHR.open = function (method, url) {
      try {
        this.__mobdev = { method: String(method || 'GET').toUpperCase(), url: new URL(url, location.href).href };
      } catch (e) { /* ignora */ }
      return origOpen.apply(this, arguments);
    };
    XHR.send = function () {
      try {
        var info = this.__mobdev, xhr = this;
        if (info && !isOwn(info.url)) {
          info.start = now();
          xhr.addEventListener('loadend', safe(function () {
            if (xhr.status === 0) netEvent(info.method, info.url, 0, info.start, 'erro de rede ou CORS');
            else if (xhr.status >= 400) netEvent(info.method, info.url, xhr.status, info.start);
          }));
        }
      } catch (e) { /* ignora */ }
      return origSend.apply(this, arguments);
    };
  }

  // ---------- hooks: navegação e visibilidade ----------

  var lastUrl = location.href;
  var onNav = safe(function (how) {
    if (location.href === lastUrl) return;
    var from = lastUrl;
    lastUrl = location.href;
    send({ type: 'navigation', level: 'info', message: how + ' ' + location.href, extra: { from: from, how: how } });
  });
  ['pushState', 'replaceState'].forEach(function (name) {
    var orig = history[name];
    if (typeof orig !== 'function') return;
    history[name] = function () {
      var r = orig.apply(this, arguments);
      onNav(name);
      return r;
    };
  });
  window.addEventListener('popstate', function () { onNav('popstate'); });
  window.addEventListener('hashchange', function () { onNav('hashchange'); });

  document.addEventListener('visibilitychange', safe(function () {
    send({ type: 'visibility', level: 'info', message: document.visibilityState });
  }));

  // ---------- saída da página ----------

  window.addEventListener('pagehide', safe(function () {
    if (!state.buffer.length || !navigator.sendBeacon) return;
    var url = '/__mobdev/beacon?k=' + encodeURIComponent(state.key) + '&d=' + encodeURIComponent(state.deviceId);
    navigator.sendBeacon(url, '[' + state.buffer.join(',') + ']');
    state.buffer = [];
  }));

  connect();
})();
