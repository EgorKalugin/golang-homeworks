import assert from 'node:assert/strict';
import {spawnSync} from 'node:child_process';
import {randomUUID} from 'node:crypto';
import {readFileSync} from 'node:fs';
import {runInNewContext} from 'node:vm';

const api = process.env.CASHCRAFT_TEST_URL;
if (!api) {
  throw new Error('Set CASHCRAFT_TEST_URL to a running test Gateway.');
}
const apiURL = new URL(api);
assert.equal(apiURL.pathname, '/');
assert.match(apiURL.protocol, /^https?:$/);

const sheets = new Map();
const properties = new Map();
const triggers = [];
const alerts = [];
const calls = [];
let interruptNextWrite = false;
let redirectNextWrite = false;

class Range {
  constructor(sheet, row, column, rows = 1, columns = 1) {
    Object.assign(this, {sheet, row, column, rows, columns});
  }

  getSheet() { return this.sheet; }
  getRow() { return this.row; }
  getColumn() { return this.column; }
  getNumRows() { return this.rows; }
  getNumColumns() { return this.columns; }
  getValue() { return this.sheet.read(this.row, this.column); }
  isChecked() { return this.getValue() === true; }

  getValues() {
    return Array.from({length: this.rows}, (_, row) =>
      Array.from({length: this.columns}, (_, col) => this.sheet.read(this.row + row, this.column + col)));
  }

  setValue(value) { return this.setValues([[value]]); }
  setRichTextValue(value) { return this.setRichTextValues([[value]]); }
  setValues(values) {
    assert.equal(values.length, this.rows);
    values.forEach((row, i) => {
      assert.equal(row.length, this.columns);
      row.forEach((value, j) => {
        assert(!(typeof value === 'string' && value.startsWith('=')), 'Formula written by setValues');
        this.sheet.write(this.row + i, this.column + j, value);
      });
    });
    return this;
  }

  setRichTextValues(values) {
    values.forEach((row, i) => row.forEach((value, j) =>
      this.sheet.write(this.row + i, this.column + j, value.text)));
    return this;
  }

  clearContent() {
    return this.setValues(Array.from({length: this.rows}, () => Array(this.columns).fill('')));
  }

  setBackground() { return this; }
  setFontColor() { return this; }
  setFontWeight() { return this; }
  setNumberFormat() { return this; }
  setDataValidation() { return this; }
}

class Sheet {
  constructor(name) {
    this.name = name;
    this.cells = new Map();
  }

  getName() { return this.name; }
  read(row, col) { return this.cells.get(row)?.get(col) ?? ''; }
  write(row, col, value) {
    if (!this.cells.has(row)) this.cells.set(row, new Map());
    this.cells.get(row).set(col, value);
  }

  getRange(rowOrA1, col, rows, columns) {
    if (typeof rowOrA1 === 'number') return new Range(this, rowOrA1, col, rows, columns);
    const [, letter, start, end] = /^([A-Z])(\d+)(?::[A-Z](\d*))?$/.exec(rowOrA1);
    const size = end === undefined ? 1 : (Number(end) || 1000) - Number(start) + 1;
    return new Range(this, Number(start), letter.charCodeAt(0) - 64, size);
  }

  getLastRow() {
    return Math.max(0, ...[...this.cells].filter(([, cells]) => [...cells.values()].some(value => value !== ''))
      .map(([row]) => row));
  }

  getMaxRows() { return 1000; }
  setFrozenRows() {}
  setColumnWidth() {}
}

const book = {
  getId: () => 'cashcraft-demo',
  getSpreadsheetTimeZone: () => 'Europe/Moscow',
  getSheetByName: name => sheets.get(name),
  insertSheet: name => {
    const sheet = new Sheet(name);
    sheets.set(name, sheet);
    return sheet;
  },
  toast: () => {},
};

function fetchFromGateway(url, options) {
  assert(url.startsWith('https://cashcraft.test/'));
  assert.equal(options.followRedirects, false);
  assert.equal(options.muteHttpExceptions, true);
  const target = new URL(url.slice('https://cashcraft.test'.length), apiURL);
  calls.push(target.pathname);
  if (interruptNextWrite && target.pathname === '/api/transactions') {
    interruptNextWrite = false;
    throw new Error('Simulated network interruption');
  }
  const headers = {...options.headers};
  if (options.contentType) headers['Content-Type'] = options.contentType;
  const program = `
    import {readFileSync} from 'node:fs';
    try {
      const {url, method, headers, body} = JSON.parse(readFileSync(0, 'utf8'));
      const response = await fetch(url, {method, headers, body, redirect: 'manual', signal: AbortSignal.timeout(10000)});
      console.log(JSON.stringify({status: response.status, text: await response.text()}));
    } catch (error) {
      console.error(error.message);
      process.exitCode = 1;
    }
  `;
  const result = spawnSync(process.execPath, ['--input-type=module', '-e', program], {
    input: JSON.stringify({
      url: target.href, method: options.method.toUpperCase(), headers, body: options.payload,
    }),
    encoding: 'utf8',
    timeout: 12000,
  });
  assert.equal(result.status, 0, String(result.stderr));
  const {status, text} = JSON.parse(result.stdout);
  if (redirectNextWrite && target.pathname === '/api/transactions') {
    redirectNextWrite = false;
    assert.equal(status, 201);
    return {getResponseCode: () => 303, getContentText: () => '<html>Redirecting</html>'};
  }
  return {getResponseCode: () => status, getContentText: () => text};
}

const lock = {waitLock() {}, tryLock: () => true, releaseLock() {}};
const context = {
  Date,
  SpreadsheetApp: {
    getActiveSpreadsheet: () => book,
    getUi: () => ({alert: message => alerts.push(message)}),
    flush() {},
    newDataValidation: () => ({requireCheckbox() { return this; }, setAllowInvalid() { return this; }, build() {}}),
    newRichTextValue: () => ({setText(text) { this.text = text; return this; }, build() { return {text: this.text}; }}),
  },
  LockService: {getUserLock: () => lock, getDocumentLock: () => lock},
  PropertiesService: {
    getUserProperties: () => ({
      getProperty: key => properties.get(key),
      setProperties: all => Object.entries(all).forEach(([key, value]) => properties.set(key, value)),
      deleteProperty: key => properties.delete(key),
    }),
  },
  ScriptApp: {
    getProjectTriggers: () => triggers.slice(),
    deleteTrigger: trigger => triggers.splice(triggers.indexOf(trigger), 1),
    newTrigger: handler => ({
      forSpreadsheet(spreadsheet) { this.spreadsheet = spreadsheet; return this; },
      onEdit() { return this; },
      create() { triggers.push({getHandlerFunction: () => handler, getTriggerSourceId: () => this.spreadsheet.getId()}); },
    }),
  },
  UrlFetchApp: {fetch: fetchFromGateway},
  Utilities: {
    formatDate: (value, timeZone, format) => {
      assert.equal(format, 'yyyy-MM-dd');
      const fields = Object.fromEntries(new Intl.DateTimeFormat('en', {
        timeZone, year: 'numeric', month: '2-digit', day: '2-digit',
      }).formatToParts(value).map(({type, value}) => [type, value]));
      return [fields.year, fields.month, fields.day].join('-');
    },
  },
};
runInNewContext(readFileSync(new URL('./Code.gs', import.meta.url), 'utf8'), context, {filename: 'Code.gs'});

const account = {
  host: 'https://cashcraft.test',
  email: 'sheets-' + randomUUID() + '@example.test',
  password: randomUUID(),
};
context.initializeCashCraft();
context.connectCashCraft({...account, register: true});
context.connectCashCraft({...account, register: false});
assert.equal(triggers.length, 1);

function check(sheet, row, column, value = true) {
  const box = sheet.getRange(row, column);
  box.setValue(value);
  context.sendCashCraftEdit({source: book, range: box, value: value ? 'TRUE' : 'FALSE'});
}

const budget = sheets.get('Бюджеты');
const transactions = sheets.get('Транзакции');
const report = sheets.get('Отчёт');
budget.getRange(2, 1, 1, 2).setValues([['Продукты', 1000]]);
check(budget, 2, 3);
assert.equal(budget.read(2, 4), 'Сохранено');

transactions.getRange(2, 1, 1, 4).setValues([[380, 'Продукты', 'Покупка', new Date('2025-09-11T21:15:00Z')]]);
const callsBefore = calls.length;
check(transactions, 2, 5, false);
assert.equal(calls.length, callsBefore);
check(transactions, 2, 5);
assert.equal(transactions.read(2, 6), 'Сохранено');
check(transactions, 2, 5, false);
check(transactions, 2, 5);
assert.equal(calls.length, callsBefore + 1);

transactions.getRange(3, 1, 1, 4).setValues([[700, 'Продукты', 'Поверх лимита', '2025-09-12']]);
check(transactions, 3, 5);
assert.match(transactions.read(3, 6), /HTTP 409/);
assert.equal(transactions.read(3, 5), false);

transactions.getRange(4, 1, 1, 4).setValues([[10, 'Продукты', 'Сбой связи', '2025-09-12']]);
interruptNextWrite = true;
check(transactions, 4, 5);
assert.match(transactions.read(4, 6), /Проверьте результат перед повтором/);
const callsAfterInterruption = calls.length;
check(transactions, 4, 5);
assert.equal(calls.length, callsAfterInterruption);

transactions.getRange(5, 1, 1, 4).setValues([[10, 'Продукты', 'Ответ через прокси', '2025-09-13']]);
redirectNextWrite = true;
check(transactions, 5, 5);
assert.match(transactions.read(5, 6), /Проверьте результат перед повтором.*HTTP 303/);
const callsAfterRedirect = calls.length;
check(transactions, 5, 5);
assert.equal(calls.length, callsAfterRedirect);

report.getRange('B1:B2').setValues([['2025-09-12'], ['2025-09-12']]);
context.refreshCashCraftReport();
assert.deepEqual(alerts, []);
assert.equal(report.read(3, 2), 380);
assert.deepEqual(report.getRange(6, 1, 1, 4).getValues(), [['Продукты', 380, 1000, 0.38]]);

context.disconnectCashCraft();
assert.equal(triggers.length, 0);
assert.equal(properties.size, 0);
console.log('Бюджет: «Продукты» 1000. Транзакция: 380. Повтор флажка: без дубликата.');
console.log('Сверх лимита: HTTP 409. Отчёт за 2025-09-12: «Продукты» 380 из 1000 (38 %).');
