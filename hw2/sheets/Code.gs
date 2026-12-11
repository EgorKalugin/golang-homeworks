const CASHCRAFT = {
  transactions: {
    sheet: 'Транзакции',
    headers: ['Сумма', 'Категория', 'Описание', 'Дата', 'Отправить', 'Статус'],
    sendColumn: 5,
    path: '/api/transactions',
  },
  budgets: {
    sheet: 'Бюджеты',
    headers: ['Категория', 'Лимит', 'Отправить', 'Статус'],
    sendColumn: 3,
    path: '/api/budgets',
  },
  report: {
    sheet: 'Отчёт',
    headers: ['Категория', 'Траты', 'Лимит', '% лимита'],
    headerRow: 5,
  },
  hostProperty: 'cashcraft.host',
  tokenProperty: 'cashcraft.token',
  editHandler: 'sendCashCraftEdit',
  saved: 'Сохранено',
  sending: 'Отправляется…',
  unknown: 'Проверьте результат перед повтором',
  maxAmount: 999999999999,
};

function onOpen() {
  SpreadsheetApp.getUi().createMenu('CashCraft')
    .addItem('Подготовить листы', 'initializeCashCraft')
    .addItem('Подключить API', 'showCashCraftConnection')
    .addItem('Обновить отчёт', 'refreshCashCraftReport')
    .addItem('Отключить API', 'disconnectCashCraft')
    .addToUi();
}

function initializeCashCraft() {
  const book = SpreadsheetApp.getActiveSpreadsheet();
  const tx = prepareSheet_(book, CASHCRAFT.transactions, 1, [125, 160, 260, 120, 110, 340]);
  const budgets = prepareSheet_(book, CASHCRAFT.budgets, 1, [210, 125, 110, 340]);
  const report = prepareSheet_(book, CASHCRAFT.report, CASHCRAFT.report.headerRow, [210, 125, 125, 125]);

  tx.getRange('A2:A').setNumberFormat('#,##0');
  tx.getRange('D2:D').setNumberFormat('yyyy-mm-dd');
  budgets.getRange('B2:B').setNumberFormat('#,##0');
  const checkbox = SpreadsheetApp.newDataValidation().requireCheckbox().setAllowInvalid(false).build();
  tx.getRange('E2:E').setDataValidation(checkbox);
  budgets.getRange('C2:C').setDataValidation(checkbox);
  report.getRange('A1:A3').setValues([['С'], ['По'], ['Итого']]).setFontWeight('bold');
  report.getRange('B1:B2').setNumberFormat('yyyy-mm-dd');
  report.getRange('B3').setNumberFormat('#,##0');
  report.getRange('B6:C').setNumberFormat('#,##0');
  report.getRange('D6:D').setNumberFormat('0.0%');
  book.toast('Укажите адрес API в меню CashCraft → Подключить API.', 'CashCraft');
}

function prepareSheet_(book, config, headerRow, widths) {
  const sheet = book.getSheetByName(config.sheet) || book.insertSheet(config.sheet);
  const header = sheet.getRange(headerRow, 1, 1, config.headers.length);
  const current = header.getValues()[0];
  if (current.some(value => value !== '') && current.some((value, i) => value !== config.headers[i])) {
    throw new Error('В листе «' + config.sheet + '» уже есть другая таблица. Переименуйте её и повторите подготовку.');
  }
  header.setValues([config.headers]).setBackground('#164e63').setFontColor('#ffffff').setFontWeight('bold');
  sheet.setFrozenRows(headerRow);
  widths.forEach((width, i) => sheet.setColumnWidth(i + 1, width));
  return sheet;
}

function showCashCraftConnection() {
  const dialog = HtmlService.createHtmlOutputFromFile('Connection').setWidth(420).setHeight(420);
  SpreadsheetApp.getUi().showModalDialog(dialog, 'Подключение CashCraft');
}

function connectCashCraft(form) {
  const host = String(form.host || '').trim().replace(/\/+$/, '');
  // Accept an HTTPS origin only. Credentials and bearer tokens stay on that origin.
  if (!/^https:\/\/[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?(?::[0-9]{1,5})?$/i.test(host)) {
    throw new Error('Укажите HTTPS-адрес API без пути, например https://api.example.com.');
  }
  const book = SpreadsheetApp.getActiveSpreadsheet();
  requireCashCraftSheet_(book, CASHCRAFT.transactions.sheet);
  requireCashCraftSheet_(book, CASHCRAFT.budgets.sheet);
  const action = form.register ? 'register' : 'login';
  const token = requestCashCraft_(host, '/api/auth/' + action, 'post', {
    email: String(form.email || '').trim(),
    password: String(form.password || ''),
  });
  if (typeof token.token !== 'string' || !token.token) {
    throw new Error('API не вернул токен.');
  }
  const lock = LockService.getUserLock();
  lock.waitLock(10000);
  try {
    const triggers = cashCraftTriggers_(book);
    if (!triggers.length) {
      ScriptApp.newTrigger(CASHCRAFT.editHandler).forSpreadsheet(book).onEdit().create();
    }
    triggers.slice(1).forEach(trigger => ScriptApp.deleteTrigger(trigger));
    PropertiesService.getUserProperties().setProperties({
      [CASHCRAFT.hostProperty]: host,
      [CASHCRAFT.tokenProperty]: token.token,
    });
  } finally {
    lock.releaseLock();
  }
}

function disconnectCashCraft() {
  const book = SpreadsheetApp.getActiveSpreadsheet();
  const lock = LockService.getUserLock();
  lock.waitLock(10000);
  try {
    cashCraftTriggers_(book).forEach(trigger => ScriptApp.deleteTrigger(trigger));
    const properties = PropertiesService.getUserProperties();
    properties.deleteProperty(CASHCRAFT.tokenProperty);
    properties.deleteProperty(CASHCRAFT.hostProperty);
  } finally {
    lock.releaseLock();
  }
  book.toast('Автоматическая отправка отключена.', 'CashCraft');
}

function cashCraftTriggers_(book) {
  return ScriptApp.getProjectTriggers().filter(trigger =>
    trigger.getHandlerFunction() === CASHCRAFT.editHandler &&
    trigger.getTriggerSourceId() === book.getId());
}

function sendCashCraftEdit(event) {
  if (!event || !event.range || event.value !== 'TRUE') {
    return;
  }
  const checkbox = event.range;
  const sheet = checkbox.getSheet();
  const config = [CASHCRAFT.transactions, CASHCRAFT.budgets]
    .find(item => item.sheet === sheet.getName());
  if (!config || checkbox.getRow() < 2 || checkbox.getColumn() !== config.sendColumn ||
      checkbox.getNumRows() !== 1 || checkbox.getNumColumns() !== 1) {
    return;
  }

  const lock = LockService.getDocumentLock();
  if (!lock.tryLock(15000)) {
    event.source.toast('Снимите и снова поставьте флажок, чтобы отправить строку.', 'CashCraft');
    return;
  }
  try {
    if (checkbox.isChecked() !== true) {
      return;
    }
    const row = checkbox.getRow();
    const status = sheet.getRange(row, config.sendColumn + 1);
    const previous = String(status.getValue());
    if (previous === CASHCRAFT.saved) {
      return;
    }
    if (previous === CASHCRAFT.sending || previous.startsWith(CASHCRAFT.unknown)) {
      checkbox.setValue(false);
      return;
    }

    try {
      const values = sheet.getRange(row, 1, 1, config.sendColumn - 1).getValues()[0];
      const payload = config === CASHCRAFT.transactions ? {
        amount: money_(values[0]),
        category: category_(values[1]),
        description: String(values[2]),
        date: date_(values[3], event.source.getSpreadsheetTimeZone()),
      } : {
        category: category_(values[0]),
        limit: money_(values[1]),
      };
      const connection = cashCraftConnection_();
      status.setValue(CASHCRAFT.sending);
      SpreadsheetApp.flush();
      requestCashCraft_(connection.host, config.path, 'post', payload, connection.token);
    } catch (error) {
      const message = (error.uncertain ? CASHCRAFT.unknown + '. ' : '') + error.message;
      status.setRichTextValue(SpreadsheetApp.newRichTextValue().setText(message).build());
      checkbox.setValue(false);
      return;
    }
    status.setValue(CASHCRAFT.saved);
  } finally {
    SpreadsheetApp.flush();
    lock.releaseLock();
  }
}

function refreshCashCraftReport() {
  const book = SpreadsheetApp.getActiveSpreadsheet();
  try {
    const sheet = requireCashCraftSheet_(book, CASHCRAFT.report.sheet);
    const values = sheet.getRange('B1:B2').getValues();
    const timeZone = book.getSpreadsheetTimeZone();
    const from = date_(values[0][0], timeZone);
    const to = date_(values[1][0], timeZone);
    const connection = cashCraftConnection_();
    const path = '/api/reports/summary?from=' + encodeURIComponent(from) + '&to=' + encodeURIComponent(to);
    const report = requestCashCraft_(connection.host, path, 'get', null, connection.token);
    if (!Array.isArray(report.categories) || !Number.isFinite(report.total)) {
      throw new Error('API вернул неполный отчёт.');
    }
    writeCashCraftReport_(sheet, report);
    book.toast('Отчёт обновлён.', 'CashCraft');
  } catch (error) {
    SpreadsheetApp.getUi().alert(error.message);
  }
}

function writeCashCraftReport_(sheet, report) {
  const first = CASHCRAFT.report.headerRow + 1;
  const oldRows = sheet.getLastRow() - CASHCRAFT.report.headerRow;
  const missing = first + report.categories.length - 1 - sheet.getMaxRows();
  if (missing > 0) {
    sheet.insertRowsAfter(sheet.getMaxRows(), missing);
  }
  if (oldRows > 0) {
    sheet.getRange(first, 1, oldRows, 4).clearContent();
  }
  sheet.getRange('B3').setValue(report.total);
  const items = report.categories;
  if (items.length) {
    const names = items.map(item => [SpreadsheetApp.newRichTextValue().setText(item.category).build()]);
    const totals = items.map(item => [
      item.total,
      item.budget_limit ?? '',
      item.budget_used_percent == null ? '' : item.budget_used_percent / 100,
    ]);
    sheet.getRange(first, 1, items.length, 1).setRichTextValues(names);
    sheet.getRange(first, 2, items.length, 3).setValues(totals);
  }
}

function cashCraftConnection_() {
  const properties = PropertiesService.getUserProperties();
  const host = properties.getProperty(CASHCRAFT.hostProperty);
  const token = properties.getProperty(CASHCRAFT.tokenProperty);
  if (!host || !token) {
    throw new Error('Подключите API через меню CashCraft.');
  }
  return {host, token};
}

function requireCashCraftSheet_(book, name) {
  const sheet = book.getSheetByName(name);
  if (!sheet) {
    throw new Error('Подготовьте листы через меню CashCraft.');
  }
  return sheet;
}

function requestCashCraft_(host, path, method, payload, token) {
  const options = {method, muteHttpExceptions: true, followRedirects: false, timeoutSeconds: 10};
  if (payload !== null) {
    options.contentType = 'application/json';
    options.payload = JSON.stringify(payload);
  }
  if (token) {
    options.headers = {Authorization: 'Bearer ' + token};
  }
  let response;
  try {
    response = UrlFetchApp.fetch(host + path, options);
  } catch (_error) {
    throw cashCraftHttpError_('Связь с API прервалась.', true);
  }
  const status = response.getResponseCode();
  let body;
  try {
    body = JSON.parse(response.getContentText());
  } catch (_error) {
    throw cashCraftHttpError_('API вернул неожиданный ответ (HTTP ' + status + ').', status < 300 || status >= 500);
  }
  if (status === 401 && token) {
    throw new Error('Войдите снова через CashCraft → Подключить API.');
  }
  if (status < 200 || status >= 300) {
    throw cashCraftHttpError_('HTTP ' + status + (body && body.error ? ' · ' + String(body.error).slice(0, 250) : ''),
      status >= 500);
  }
  if (!body || typeof body !== 'object') {
    throw cashCraftHttpError_('API вернул неожиданные данные.', true);
  }
  return body;
}

function cashCraftHttpError_(message, uncertain) {
  const error = new Error(message);
  error.uncertain = uncertain;
  return error;
}

function date_(value, timeZone) {
  if (value instanceof Date && !isNaN(value.getTime())) {
    return Utilities.formatDate(value, timeZone, 'yyyy-MM-dd');
  }
  const str = String(value).trim();
  if (!/^\d{4}-\d{2}-\d{2}$/.test(str)) {
    throw new Error('Укажите дату в формате ГГГГ-ММ-ДД.');
  }
  return str;
}

function money_(value) {
  const amount = Number(value);
  if (!Number.isSafeInteger(amount) || typeof value === 'boolean' || amount < 1 || amount > CASHCRAFT.maxAmount) {
    throw new Error('Укажите положительную целую сумму до 999 999 999 999.');
  }
  return amount;
}

function category_(value) {
  const category = String(value).trim();
  if (!category) {
    throw new Error('Укажите категорию.');
  }
  return category;
}
