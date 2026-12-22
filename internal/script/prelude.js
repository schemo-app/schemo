// The `pm` API a script is written against, in JS, over a handful of Go functions. It is here and not
// in Go because it is a language rather than a translation: the assertion chain, the header list and
// the way a logged value prints are all things a person reads while writing a script.
//
// The bridge is the only way out of the sandbox — a script cannot reach a file or a timer, and the network
// only through `pm.sendRequest` — and it is deleted before the script itself runs, so all a script sees is `pm` and `console`.
//
// Kept to ES5.1-and-a-half on purpose: no optional chaining, no `??`, no `flat`. What a sandbox
// supports should be obvious from reading it, not from knowing which goja release this is.
(function (bridge) {
  'use strict';

  // A value as it reads in a log line: strings are themselves, everything else is JSON when it can be,
  // because an object printed as `[object Object]` is a log line that hides the thing it logged.
  const print = (value) => {
    if (typeof value === 'string') return value;
    if (typeof value === 'undefined') return 'undefined';
    if (value === null) return 'null';
    try {
      const json = JSON.stringify(value);
      if (typeof json === 'string') return json;
    } catch (error) {
      // Cyclic values cannot be serialized; fall back to their string representation.
    }
    return String(value);
  };

  const text = (value) => (value === undefined || value === null ? '' : String(value));

  const typeOf = (value) => Object.prototype.toString.call(value).slice(8, -1).toLowerCase();

  // Comparison by value and not by reference: a test on a parsed response compares what it holds, and
  // two objects with the same keys in another order are the same object to whoever wrote the script.
  const equal = (a, b) => {
    if (a === b) return true;
    if (typeof a !== 'object' || typeof b !== 'object' || a === null || b === null) return false;
    if (a instanceof Date || b instanceof Date) {
      return a instanceof Date && b instanceof Date && a.getTime() === b.getTime();
    }
    const aArray = Array.isArray(a);
    if (aArray !== Array.isArray(b)) return false;
    if (aArray) {
      if (a.length !== b.length) return false;
      for (let i = 0; i < a.length; i++) if (!equal(a[i], b[i])) return false;
      return true;
    }
    const aKeys = Object.keys(a);
    const bKeys = Object.keys(b);
    if (aKeys.length !== bKeys.length) return false;
    for (let i = 0; i < aKeys.length; i++) {
      const key = aKeys[i];
      if (!Object.prototype.hasOwnProperty.call(b, key)) return false;
      if (!equal(a[key], b[key])) return false;
    }
    return true;
  };

  const contains = (haystack, needle) => {
    if (typeof haystack === 'string') return haystack.indexOf(text(needle)) >= 0;
    if (Array.isArray(haystack)) {
      for (let i = 0; i < haystack.length; i++) if (equal(haystack[i], needle)) return true;
      return false;
    }
    if (haystack !== null && typeof haystack === 'object') {
      if (needle === null || typeof needle !== 'object') return false;
      const keys = Object.keys(needle);
      for (let i = 0; i < keys.length; i++) {
        const key = keys[i];
        if (!Object.prototype.hasOwnProperty.call(haystack, key)) return false;
        if (!equal(haystack[key], needle[key])) return false;
      }
      return true;
    }
    return false;
  };

  // Headers as Postman names them — `key` and `value` — and with lookups that ignore case, because
  // HTTP does. A pre-request script adds, replaces and removes here; what it leaves is what is sent.
  const headerList = (items, mutable) => {
    const keyOf = (header) => text(header && header.key !== undefined ? header.key : header && header.name);
    const at = (name) => {
      for (let i = 0; i < items.length; i++) if (keyOf(items[i]).toLowerCase() === text(name).toLowerCase()) return i;
      return -1;
    };
    const list = {
      __items: items,
      get: (name) => {
        const found = at(name);
        return found < 0 ? null : text(items[found].value);
      },
      has: (name) => at(name) >= 0,
      all: () => items.map((item) => ({ key: keyOf(item), value: text(item.value) })),
    };
    if (mutable) {
      list.add = (header) => { items.push({ key: keyOf(header), value: text(header.value) }); };
      list.upsert = (header) => {
        const pair = { key: keyOf(header), value: text(header.value) };
        const found = at(keyOf(header));
        if (found < 0) items.push(pair); else items[found] = pair;
      };
      list.remove = (name) => {
        for (let i = items.length - 1; i >= 0; i--) if (keyOf(items[i]).toLowerCase() === text(name).toLowerCase()) items.splice(i, 1);
      };
    }
    return list;
  };

  const sizeOf = (value) => (value === null || value === undefined ? -1 : value.length);

  // `expect(x).to.be.a('string')` reads well and asserts once, so the words between the two are the
  // same assertion again. `not` is the one that is not decoration.
  class Assertion {
    constructor(value, negated, deep) {
      this.__value = value;
      this.__negated = negated;
      this.__deep = Boolean(deep);
    }

    // The same words about something else: the value of a property, the length of a list.
    __about(value) {
      return new Assertion(value, this.__negated, this.__deep);
    }

    // The two wordings of one failure: what should have been and what was, and the same the other way
    // round, because `not expected 200, got 200` is a sentence nobody should have to parse.
    __fail(positive, negative) {
      throw new Error(this.__negated ? negative : positive);
    }

    __ok(passed) {
      return passed !== this.__negated;
    }

    equal(expected) {
      if (this.__deep) return this.eql(expected);
      if (!this.__ok(this.__value === expected)) {
        this.__fail('expected ' + print(expected) + ', got ' + print(this.__value),
          'value equals ' + print(expected) + ', but should not');
      }
      return this;
    }

    eql(expected) {
      if (!this.__ok(equal(this.__value, expected))) {
        this.__fail('expected ' + print(expected) + ', got ' + print(this.__value),
          'value equals ' + print(expected) + ', but should not');
      }
      return this;
    }

    __type(expected) {
      const wanted = text(expected).toLowerCase();
      const got = typeOf(this.__value);
      if (!this.__ok(got === wanted)) {
        this.__fail('expected ' + wanted + ', got ' + got, 'value is ' + got + ', but should not be');
      }
      return this;
    }

    __include(expected) {
      if (!this.__ok(contains(this.__value, expected))) {
        this.__fail(print(this.__value) + ' does not include ' + print(expected),
          print(this.__value) + ' includes ' + print(expected) + ', but should not');
      }
      return this;
    }

    property(name, ...expected) {
      const holds = this.__value !== null && typeof this.__value === 'object' &&
        Object.prototype.hasOwnProperty.call(this.__value, name);
      const held = holds ? this.__value[name] : undefined;
      if (expected.length === 0 || (!holds && !this.__negated)) {
        if (!this.__ok(holds)) {
          this.__fail('value has no property ' + print(name),
            'value has property ' + print(name) + ', but should not');
        }
      } else if (!this.__ok(holds && equal(held, expected[0]))) {
        this.__fail('property ' + print(name) + ' equals ' + print(held) + ', expected ' + print(expected[0]),
          'property ' + print(name) + ' equals ' + print(expected[0]) + ', but should not');
      }
      return this.__about(held);
    }

    keys(...expected) {
      const wanted = expected.length === 1 && Array.isArray(expected[0]) ? expected[0] : expected;
      const got = this.__value !== null && typeof this.__value === 'object' ? Object.keys(this.__value) : [];
      const all = wanted.every((key) => got.indexOf(text(key)) >= 0);
      if (!this.__ok(all && (this.__some || got.length === wanted.length))) {
        this.__fail('keys ' + print(got) + ', expected ' + print(wanted),
          'keys ' + print(got) + ', but should not be ' + print(wanted));
      }
      return this;
    }

    // The words about a response, for `pm.response.to` as well as `pm.expect(pm.response).to`.
    status(expected) {
      const answer = this.__value;
      const got = typeof expected === 'string' ? answer.status : answer.code;
      if (!this.__ok(got === expected)) {
        this.__fail('expected status ' + print(expected) + ', got ' + print(got),
          'status is ' + print(expected) + ', but should not be');
      }
      return this;
    }

    header(name, ...expected) {
      const got = this.__value.headers.get(name);
      if (!this.__ok(got !== null && (expected.length === 0 || got === text(expected[0])))) {
        const wanted = 'header ' + print(name) + (expected.length > 0 ? ': ' + print(expected[0]) : '');
        this.__fail('expected ' + wanted + (got === null ? ', got none' : ', got ' + print(got)),
          'response has ' + wanted + ', but should not');
      }
      return this;
    }

    // With nothing expected it is whether the body is JSON at all; with a path, what stands there.
    jsonBody(...expected) {
      let body;
      let parsed = true;
      try {
        body = this.__value.json();
      } catch (error) {
        parsed = false;
      }
      let passed = parsed;
      if (parsed && typeof expected[0] === 'string') {
        const steps = expected[0].replace(/\[(\w+)\]/g, '.$1').split('.').filter((step) => step !== '');
        for (let i = 0; i < steps.length; i++) body = body === null || body === undefined ? undefined : body[steps[i]];
        passed = expected.length > 1 ? equal(body, expected[1]) : body !== undefined;
      } else if (parsed && expected.length > 0) {
        passed = equal(body, expected[0]);
      }
      if (!this.__ok(passed)) {
        const wanted = expected.length > 0 ? 'JSON body with ' + expected.map(print).join(' = ') : 'JSON body';
        this.__fail('expected ' + wanted + ', got ' + (parsed ? print(body) : 'a body that is not JSON'),
          'response has ' + wanted + ', but should not');
      }
      return this;
    }

    body(...expected) {
      const got = this.__value.text();
      const passed = expected.length === 0 ? got !== '' :
        expected[0] instanceof RegExp ? expected[0].test(got) : got === text(expected[0]);
      if (!this.__ok(passed)) {
        this.__fail('expected body ' + print(expected[0]) + ', got ' + print(got),
          'body is ' + print(got) + ', but should not be');
      }
      return this;
    }

    __length(expected) {
      const size = sizeOf(this.__value);
      if (!this.__ok(size === expected)) {
        this.__fail('length ' + print(size) + ', expected ' + print(expected),
          'length ' + print(size) + ', but should not be ' + print(expected));
      }
      return this;
    }

    match(expected) {
      const pattern = expected instanceof RegExp ? expected : new RegExp(text(expected));
      if (!this.__ok(pattern.test(text(this.__value)))) {
        this.__fail(print(this.__value) + ' does not match ' + pattern,
          print(this.__value) + ' matches ' + pattern + ', but should not');
      }
      return this;
    }

    above(expected) {
      if (!this.__ok(this.__value > expected)) {
        this.__fail(print(this.__value) + ' not above ' + print(expected),
          print(this.__value) + ' above ' + print(expected) + ', but should not');
      }
      return this;
    }

    below(expected) {
      if (!this.__ok(this.__value < expected)) {
        this.__fail(print(this.__value) + ' not below ' + print(expected),
          print(this.__value) + ' below ' + print(expected) + ', but should not');
      }
      return this;
    }

    least(expected) {
      if (!this.__ok(this.__value >= expected)) {
        this.__fail(print(this.__value) + ' below ' + print(expected),
          print(this.__value) + ' not below ' + print(expected) + ', but should not');
      }
      return this;
    }

    most(expected) {
      if (!this.__ok(this.__value <= expected)) {
        this.__fail(print(this.__value) + ' above ' + print(expected),
          print(this.__value) + ' not above ' + print(expected) + ', but should not');
      }
      return this;
    }

    oneOf(expected) {
      const list = Array.isArray(expected) ? expected : [];
      let found = false;
      for (let i = 0; i < list.length; i++) if (equal(list[i], this.__value)) found = true;
      if (!this.__ok(found)) {
        this.__fail(print(this.__value) + ' not one of ' + print(list),
          print(this.__value) + ' one of ' + print(list) + ', but should not');
      }
      return this;
    }
  }

  const readingWords = ['to', 'be', 'been', 'is', 'that', 'which', 'and', 'has', 'have', 'with', 'at', 'of', 'same', 'but', 'does', 'still', 'also'];
  readingWords.forEach((word) => {
    Object.defineProperty(Assertion.prototype, word, { get() { return this; } });
  });
  Object.defineProperty(Assertion.prototype, 'not', {
    get() { return new Assertion(this.__value, !this.__negated, this.__deep); },
  });
  Object.defineProperty(Assertion.prototype, 'deep', {
    get() { return new Assertion(this.__value, this.__negated, true); },
  });

  // Words that both assert and lead on: `a('string')` and `a.property('id')`, `length(2)` and
  // `length.above(1)`. Called, they assert; read on from, they are what `next` makes of the assertion.
  const both = (names, method, next) => names.forEach((name) => {
    Object.defineProperty(Assertion.prototype, name, {
      get() {
        const held = this;
        const word = (...args) => held[method](...args);
        // A function's own name and length would stand in front of the words of the same names.
        delete word.name;
        delete word.length;
        return Object.setPrototypeOf(word, next(held));
      },
    });
  });
  both(['a', 'an'], '__type', (held) => held);
  both(['include', 'includes', 'contain', 'contains'], '__include', (held) => {
    const some = held.__about(held.__value);
    some.__some = true;
    return some;
  });
  both(['length', 'lengthOf'], '__length', (held) => held.__about(sizeOf(held.__value)));

  const aliases = {
    equals: 'equal', eq: 'equal', eqls: 'eql', key: 'keys', matches: 'match', string: '__include',
    gt: 'above', greaterThan: 'above', lt: 'below', lessThan: 'below',
    gte: 'least', greaterThanOrEqual: 'least', lte: 'most', lessThanOrEqual: 'most',
  };
  Object.keys(aliases).forEach((name) => { Assertion.prototype[name] = Assertion.prototype[aliases[name]]; });

  // `true`, `empty` and the rest are properties in chai and in Postman, so they are properties here:
  // a script written there keeps working, and one written here reads the same way.
  const worth = (name, check) => {
    Object.defineProperty(Assertion.prototype, name, {
      get() {
        if (!this.__ok(check(this.__value))) {
          this.__fail('expected ' + name + ', got ' + print(this.__value),
            'value ' + name + ', but should not');
        }
        return this;
      },
    });
  };
  worth('true', (value) => value === true);
  worth('false', (value) => value === false);
  worth('null', (value) => value === null);
  worth('undefined', (value) => value === undefined);
  worth('ok', (value) => (isResponse(value) ? value.code === 200 : Boolean(value)));
  worth('success', (value) => value.code >= 200 && value.code < 300);
  worth('redirection', (value) => value.code >= 300 && value.code < 400);
  worth('clientError', (value) => value.code >= 400 && value.code < 500);
  worth('serverError', (value) => value.code >= 500 && value.code < 600);
  worth('error', (value) => value.code >= 400 && value.code < 600);
  worth('accepted', (value) => value.code === 202);
  worth('badRequest', (value) => value.code === 400);
  worth('unauthorized', (value) => value.code === 401);
  worth('forbidden', (value) => value.code === 403);
  worth('notFound', (value) => value.code === 404);
  worth('rateLimited', (value) => value.code === 429);
  worth('exist', (value) => value !== null && value !== undefined);
  worth('empty', (value) => {
    if (typeof value === 'string' || Array.isArray(value)) return value.length === 0;
    if (value !== null && typeof value === 'object') return Object.keys(value).length === 0;
    return false;
  });

  const scope = (name) => ({
    get: (key) => {
      const value = bridge.get(name, text(key));
      return value === undefined ? undefined : value;
    },
    set: (key, value) => { bridge.set(name, text(key), text(value)); },
    has: (key) => bridge.get(name, text(key)) !== undefined,
    unset: (key) => { bridge.unset(name, text(key)); },
  });

  // An answer, to the request the script runs around or to one of its own.
  const responses = new WeakSet();
  const isResponse = (value) => value !== null && typeof value === 'object' && responses.has(value);
  const responseOf = (answer) => {
    const response = {
      code: answer.code,
      status: answer.status,
      responseTime: answer.responseTime,
      headers: headerList(answer.headers, false),
      text: () => answer.body,
      json: () => {
        try {
          return JSON.parse(answer.body);
        } catch (error) {
          throw new Error('response body is not valid JSON: ' + error.message);
        }
      },
    };
    Object.defineProperty(response, 'to', { get: () => new Assertion(response, false) });
    responses.add(response);
    return response;
  };

  const pairsOf = (items) => (Array.isArray(items) ? items : [])
    .filter((item) => item && !item.disabled)
    .map((item) => ({ name: text(item.key !== undefined ? item.key : item.name), value: text(item.value) }));

  const headersOf = (headers) => {
    if (!headers) return [];
    if (typeof headers === 'string') {
      return headers.split(/\r?\n/).filter((line) => line.indexOf(':') > 0).map((line) => {
        const at = line.indexOf(':');
        return { name: line.slice(0, at).trim(), value: line.slice(at + 1).trim() };
      });
    }
    if (Array.isArray(headers)) return pairsOf(headers);
    if (typeof headers.all === 'function') return pairsOf(headers.all());
    return Object.keys(headers).map((name) => ({ name: name, value: text(headers[name]) }));
  };

  const encodeForm = (rows) => rows
    .map((row) => encodeURIComponent(row.name) + '=' + encodeURIComponent(row.value)).join('&')
    // A variable is filled in after this, so its braces stay.
    .replace(/%7B%7B/g, '{{').replace(/%7D%7D/g, '}}');

  // A request as `pm.sendRequest` takes it: an address, or an object in the words of a Postman collection.
  const callOf = (given) => {
    if (typeof given === 'string') return { method: 'GET', url: given, headers: [], body: '' };
    if (given === null || typeof given !== 'object') throw new TypeError('pm.sendRequest: give it an address or a request');
    if (given.auth && given.auth.type !== 'noauth') {
      throw new Error('pm.sendRequest: write the Authorization header instead of auth');
    }
    const address = given.url;
    const call = {
      method: text(given.method || 'GET').toUpperCase(),
      url: text(address && typeof address === 'object' && address.raw !== undefined ? address.raw : address),
      headers: headersOf(given.header || given.headers),
      body: '',
    };
    const type = (value) => {
      if (!call.headers.some((header) => header.name.toLowerCase() === 'content-type')) {
        call.headers.push({ name: 'Content-Type', value: value });
      }
    };
    const body = given.body;
    if (body === undefined || body === null) return call;
    if (typeof body !== 'object') {
      call.body = text(body);
      return call;
    }
    switch (body.mode) {
      case 'raw':
        call.body = typeof body.raw === 'string' ? body.raw : JSON.stringify(body.raw);
        if (body.options && body.options.raw && body.options.raw.language === 'json') type('application/json');
        break;
      case 'urlencoded':
        call.body = typeof body.urlencoded === 'string' ? body.urlencoded : encodeForm(pairsOf(body.urlencoded));
        type('application/x-www-form-urlencoded');
        break;
      case 'graphql':
        call.body = JSON.stringify(body.graphql);
        type('application/json');
        break;
      case 'formdata':
        // A script has no files, and a collection somebody sent must not reach them through it.
        if ((body.formdata || []).some((row) => row && (row.src || row.type === 'file'))) {
          throw new Error('pm.sendRequest: a script cannot send a file');
        }
        call.form = pairsOf(body.formdata);
        break;
      default:
        if (body.mode) throw new Error('pm.sendRequest: the body mode ' + body.mode + ' is not supported');
        call.body = JSON.stringify(body);
        type('application/json');
    }
    return call;
  };

  // Both forms: with a callback, and as a promise.
  const sendRequest = (given, callback) => {
    const call = JSON.stringify(callOf(given));
    const answered = (settle) => (reason, answer) =>
      settle(reason === null ? null : new Error(reason), answer === undefined ? undefined : responseOf(answer));
    if (typeof callback === 'function') {
      bridge.send(call, answered(callback));
      return undefined;
    }
    return new Promise((resolve, reject) => {
      bridge.send(call, answered((error, response) => { if (error) reject(error); else resolve(response); }));
    });
  };

  const variables = scope('variables');
  variables.replaceIn = (template) => bridge.fill(text(template));

  const cookies = {
    get: (name) => {
      const found = bridge.cookies().filter((cookie) => cookie.key === text(name));
      return found.length > 0 ? found[0].value : undefined;
    },
    has: (name) => cookies.get(name) !== undefined,
    toObject: () => {
      const out = {};
      bridge.cookies().forEach((cookie) => { if (!(cookie.key in out)) out[cookie.key] = cookie.value; });
      return out;
    },
  };

  // The part of CryptoJS that login and signing scripts use. The bytes travel to the bridge as hex.
  class WordArray {
    constructor(hex) { this.__hex = hex; }

    get sigBytes() { return this.__hex.length / 2; }

    get words() {
      const out = [];
      for (let i = 0; i < this.__hex.length; i += 8) out.push(parseInt((this.__hex.slice(i, i + 8) + '0000000').slice(0, 8), 16) | 0);
      return out;
    }

    toString(encoder) { return (encoder || encoders.Hex).stringify(this); }
  }
  const encoder = (name) => ({
    parse: (written) => new WordArray(bridge.decode(name, text(written))),
    stringify: (bytes) => bridge.encode(name, bytes.__hex),
  });
  const encoders = {
    Hex: { parse: (written) => new WordArray(text(written).toLowerCase()), stringify: (bytes) => bytes.__hex },
    Utf8: encoder('utf8'),
    Latin1: encoder('latin1'),
    Base64: encoder('base64'),
    Base64url: {
      parse: (written) => encoders.Base64.parse(written),
      stringify: (bytes) => encoders.Base64.stringify(bytes).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, ''),
    },
  };
  const hexOf = (message) => (message instanceof WordArray ? message : encoders.Utf8.parse(message)).__hex;
  const CryptoJS = { enc: encoders };
  ['MD5', 'SHA1', 'SHA256', 'SHA512'].forEach((name) => {
    CryptoJS[name] = (message) => new WordArray(bridge.digest(name, hexOf(message)));
    CryptoJS['Hmac' + name] = (message, key) => new WordArray(bridge.digest(name, hexOf(message), hexOf(key)));
  });

  const pm = {
    variables: variables,
    environment: scope('environment'),
    globals: scope('globals'),
    collectionVariables: scope('collectionVariables'),
    cookies: cookies,
    info: {
      eventName: bridge.info.scope === 'post' ? 'test' : 'prerequest',
      iteration: 0,
      iterationCount: 1,
      requestName: bridge.info.name,
      requestId: bridge.info.id,
    },
    sendRequest: sendRequest,
    // A check that takes an argument is told by it when it is done.
    test: (name, callback) => bridge.test(text(name), typeof callback === 'function' && callback.length > 0
      ? () => new Promise((resolve, reject) => {
        callback((error) => { if (error) reject(error); else resolve(); });
      })
      : callback),
    expect: (value) => new Assertion(value, false),
    execution: { skipRequest: () => bridge.skip() },
    // The address is a string here, not Postman's Url object: a script reads and writes the whole
    // address, and the query is edited in the window. `pm.request.url.toString()` still works.
    request: (() => {
      const given = bridge.request;
      return {
        method: given.method,
        url: given.url,
        body: given.body,
        headers: headerList(given.headers, true),
      };
    })(),
  };

  const answer = bridge.response;
  if (answer) {
    pm.response = responseOf(answer);
  }

  const console = {};
  ['log', 'info', 'warn', 'error', 'debug'].forEach((level) => {
    console[level] = (...args) => bridge.log(level, args.map(print).join(' '));
  });

  globalThis.pm = pm;
  globalThis.console = console;
  globalThis.CryptoJS = CryptoJS;
  globalThis.btoa = (binary) => bridge.encode('base64', bridge.decode('latin1', text(binary)));
  globalThis.atob = (written) => bridge.encode('latin1', bridge.decode('base64', text(written)));
  // Postman's scripts ask for their libraries by name; these are the ones there are.
  const modules = { 'crypto-js': CryptoJS, btoa: globalThis.btoa, atob: globalThis.atob };
  globalThis.require = (name) => {
    if (!Object.prototype.hasOwnProperty.call(modules, name)) throw new Error('the module ' + text(name) + ' is not available');
    return modules[name];
  };
  delete globalThis.__bridge;
})(__bridge);
