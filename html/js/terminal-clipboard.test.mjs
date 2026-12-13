import assert from 'node:assert/strict';
import test from 'node:test';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import vm from 'node:vm';

const source = readFileSync(fileURLToPath(new URL('../shell/index.js', import.meta.url)), 'utf8');

function load() {
  const context = vm.createContext({
    document: {
      activeElement: null,
      getElementById() { return {}; },
    },
    navigator: {},
    $() { return { ready() {} }; },
  });
  vm.runInContext(source, context);
  return context;
}

function clipboardEvent(data) {
  const calls = [];
  return {
    clipboardData: data,
    calls,
    preventDefault() { calls.push('preventDefault'); },
    stopPropagation() { calls.push('stopPropagation'); },
  };
}

test('paste text is limited without changing smaller values', () => {
  const { page } = load();
  assert.equal(page.limitText('hello'), 'hello');
  assert.equal(page.limitText('abcdef', 3), 'abc');
  assert.equal(page.limitText('abc', 0), '');
  assert.equal(page.limitText(null), '');
  assert.equal(page.limitText('abc', -1), 'abc');
  assert.equal(page.limitText('abc', Number.NaN), 'abc');

  const large = 'x'.repeat(page.clipboardMaxLength + 1);
  assert.equal(page.limitText(large).length, page.clipboardMaxLength);
});

test('paste reads text/plain and leaves unavailable clipboard data to the browser', () => {
  const { page } = load();
  const requested = [];
  const event = clipboardEvent({
    getData(type) {
      requested.push(type);
      return 'first\r\nsecond';
    },
  });

  assert.equal(page.getPlainText(event), 'first\r\nsecond');
  assert.deepEqual(requested, ['text/plain']);
  assert.equal(page.getPlainText(clipboardEvent()), null);
  assert.equal(page.getPlainText(clipboardEvent({
    getData() { throw new Error('denied'); },
  })), null);
});

test('focused terminal paste is sent once through terminal.paste', () => {
  const { page, document } = load();
  const listeners = {};
  const element = {
    addEventListener(type, listener) { listeners[type] = listener; },
  };
  const pasted = [];
  page.terminal = {
    hasFocus() { return true; },
    paste(text) { pasted.push(text); },
  };
  page.bindClipboard(element);

  const event = clipboardEvent({ getData() { return 'pasted text'; } });
  listeners.paste(event);

  assert.deepEqual(event.calls, ['preventDefault', 'stopPropagation']);
  assert.deepEqual(pasted, ['pasted text']);
});

test('unfocused paste and missing clipboard data use browser defaults', () => {
  const { page } = load();
  const listeners = {};
  const element = {
    addEventListener(type, listener) { listeners[type] = listener; },
  };
  const pasted = [];
  page.terminal = {
    hasFocus() { return false; },
    paste(text) { pasted.push(text); },
  };
  page.bindClipboard(element);

  const focusedEvent = clipboardEvent({ getData() { return 'text'; } });
  listeners.paste(focusedEvent);
  page.terminal.hasFocus = function() { return true; };
  const missingDataEvent = clipboardEvent();
  listeners.paste(missingDataEvent);

  assert.deepEqual(focusedEvent.calls, []);
  assert.deepEqual(missingDataEvent.calls, []);
  assert.deepEqual(pasted, []);
});

test('terminal selection is copied as plain text through copy event', () => {
  const { page } = load();
  const listeners = {};
  const element = {
    addEventListener(type, listener) { listeners[type] = listener; },
  };
  page.terminal = {
    hasSelection() { return true; },
    getSelection() { return 'selected text'; },
  };
  page.bindClipboard(element);

  const writes = [];
  const event = clipboardEvent({ setData(type, text) { writes.push([type, text]); } });
  listeners.copy(event);

  assert.deepEqual(event.calls, ['preventDefault', 'stopPropagation']);
  assert.deepEqual(writes, [['text/plain', 'selected text']]);
});

test('copy without a terminal selection is not intercepted', () => {
  const { page } = load();
  const listeners = {};
  const element = {
    addEventListener(type, listener) { listeners[type] = listener; },
  };
  page.terminal = {
    hasSelection() { return false; },
    getSelection() { return 'not selected'; },
  };
  page.bindClipboard(element);

  const event = clipboardEvent({ setData() { assert.fail('must not write clipboard'); } });
  listeners.copy(event);

  assert.deepEqual(event.calls, []);
});

test('clipboard event failures and unavailable APIs select the textarea fallback', () => {
  const { page } = load();
  const event = clipboardEvent({
    setData() { throw new Error('denied'); },
  });
  let fallbacks = 0;
  page.copyWithTextarea = function() { fallbacks += 1; };

  assert.equal(page.setClipboardData(event, 'text'), false);
  assert.equal(page.writeClipboard('text'), false);

  const listeners = {};
  const element = {
    addEventListener(type, listener) { listeners[type] = listener; },
  };
  page.terminal = {
    hasSelection() { return true; },
    getSelection() { return 'selected'; },
  };
  page.bindClipboard(element);
  listeners.copy(event);

  assert.equal(fallbacks, 1);
});

test('Clipboard API permission rejection falls back to hidden textarea copy', async () => {
  const context = load();
  const { page } = context;
  let fallbacks = 0;
  page.copyWithTextarea = function(text) {
    assert.equal(text, 'selected');
    fallbacks += 1;
  };
  context.navigator.clipboard = {
    writeText() { return Promise.reject(new Error('permission denied')); },
  };

  assert.equal(page.writeClipboard('selected'), true);
  await Promise.resolve();
  await Promise.resolve();
  assert.equal(fallbacks, 1);
});

test('textarea fallback restores focus and removes its temporary element', () => {
  const { page, document } = load();
  const active = { focused: 0, focus() { this.focused += 1; } };
  document.activeElement = active;
  let appended;
  let selected = false;
  let removed;
  let copied = false;
  document.createElement = function() {
    return {
      style: {},
      setAttribute() {},
      select() { selected = true; },
    };
  };
  document.body = {
    appendChild(element) { appended = element; },
    removeChild(element) { removed = element; },
  };
  document.execCommand = function(command) {
    assert.equal(command, 'copy');
    copied = true;
    return true;
  };

  page.copyWithTextarea('fallback');

  assert.equal(appended.value, 'fallback');
  assert.equal(selected, true);
  assert.equal(copied, true);
  assert.equal(removed, appended);
  assert.equal(active.focused, 1);
});
