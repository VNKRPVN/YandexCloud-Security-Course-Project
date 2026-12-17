"use strict";
const by = id => document.getElementById(id);
let state = {};
const orders = new Map();
const orderList = by("orders");
const idFields = {order_id: by("order-input"), payment_id: by("payment-input"), event_id: by("event-input")};
let busy = false;
const action = by("step");
const amount = by("amount");
const fixture = by("fixture");
const trace = by("trace");
const firstDelivery = new Map();
const pretty = data => JSON.stringify(data, null, 2);

function loadOrder(order) {
  state = order;
  for (const [key, field] of Object.entries(idFields)) field.value = order[key] || "";
  if (order.amount_rub) amount.value = order.amount_rub;
  orderList.value = order.order_id || "";
  refresh();
}

function saveOrder(order) {
  if (!order.order_id) return;
  orders.set(order.order_id, order);
  const options = [...orders.values()].map(saved => new Option(
    [saved.order_id.slice(0, 8), saved.amount_rub + " ₽", saved.status].filter(Boolean).join(" · "), saved.order_id
  ));
  orderList.replaceChildren(new Option("Новый заказ", ""), ...options);
  loadOrder(order);
}

function draft() {
  const ids = Object.fromEntries(Object.entries(idFields).map(([key, field]) => [key, field.value.trim().toLowerCase()]));
  const saved = orders.get(ids.order_id) || {};
  return {...saved, amount_rub: saved.amount_rub || Number(amount.value), ...ids};
}

function refresh() {
  for (const field of ["order", "payment", "event"]) {
    by(field).textContent = state[field + "_id"] || "—";
  }
  by("order-status").textContent = state.status || "—";
  by("payment-status").textContent = state.event_id ? "SUCCEEDED" : state.payment_id ? "PENDING" : "—";
  by("paid").textContent = state.paid_at || "—";
  const current = draft();
  const order = "/v1/orders/" + (current.order_id || "{order_id}");
  const payment = "/v1/demo/payments/" + (current.payment_id || "{payment_id}");
  const forms = {
    create: ["POST", "/v1/orders", {amount_rub: Number(amount.value)}],
    register: ["POST", order + "/payments"],
    confirm: ["POST", payment + "/confirm"],
    deliver: ["POST", payment + "/deliver"],
    read: ["GET", order],
    audit: ["GET", "/v1/admin/webhook-audit?limit=100"],
    fixture: ["POST", "/v1/webhooks/payments", {
      event_id: current.event_id || "{event_id}", type: "payment.succeeded",
      order_id: current.order_id || "{order_id}", payment_id: current.payment_id || "{payment_id}",
      amount_rub: fixture.value === "modified" && current.amount_rub === 1000000 ? 999999
        : (current.amount_rub || Number(amount.value)) + (fixture.value === "modified" ? 1 : 0)
    }]
  };
  const [method, path, body] = forms[action.value];
  by("preview").textContent = method + " " + path + (body ? "\n" + pretty(body) : "\n(без тела)");
  fixture.disabled = busy || action.value !== "fixture";
}

const checks = {
  http: "HTTP и размер тела", headers: "Метка времени в заголовке", hmac: "Подпись HMAC",
  freshness: "Свежесть", json: "JSON и поля события", dedup: "Проверка event_id",
  payment: "Тип, заказ, платёж и сумма", commit: "Изменение заказа в PostgreSQL", audit: "Запись аудита"
};
const checkResults = {passed: "Пройдена", failed: "Отказ", skipped: "Не выполнялась", duplicate: "Повтор"};

function block(tag, value, className) {
  const node = document.createElement(tag);
  node.textContent = value;
  if (className) node.className = className;
  return node;
}

function wireView(label, headers, body) {
  const panel = block("section", "", "wire-panel");
  const entries = Object.entries(headers || {});
  panel.append(block("h3", label));
  if (entries.length) panel.append(block("pre", entries.map(([key, value]) => key + ": " + value).join("\n"), "wire-headers"));
  panel.append(block("pre", body ? pretty(body) : "Без тела"));
  return panel;
}

function disclosure(title, content) {
  const panel = document.createElement("details");
  panel.className = "trace-extra";
  panel.append(block("summary", title), content);
  return panel;
}

function httpRow(actor, details, requestBody, responseLabel) {
  const row = document.createElement("details");
  row.className = "trace-http";
  const label = document.createElement("summary");
  const line = block("span", "", "trace-line");
  const route = details.path.replace(/[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}/g, id => id.slice(0, 8) + "…");
  line.append(block("span", actor + " · " + details.method + " " + route));
  line.append(block("span", (details.status || "сбой") + (details.reason ? " · " + details.reason : ""),
    "trace-outcome" + (details.status >= 400 || !details.status ? " failed" : "")));
  label.append(line);
  const wire = block("div", "", "trace-wire");
  wire.append(wireView("Запрос", details.request_headers, requestBody),
    wireView(responseLabel || "Ответ", details.response_headers, details.response));
  row.append(label, block("p", details.method + " " + details.path, "full-route"), wire);
  return row;
}

function verification(item, exchange) {
  const panel = block("div", "", "verification");
  const preparations = {
    forged: "Учебный отправитель подставил неверный тег.",
    modified: "Учебный отправитель изменил поле после подписания.",
    expired: "Учебный отправитель подписал сообщение с заранее устаревшей меткой."
  };
  if (preparations[item.preparation]) panel.append(block("p", preparations[item.preparation]));
  const tags = exchange.hmac_tags;
  if (tags) {
    const comparison = block("div", "", "hmac-tags");
    comparison.append(
      block("p", tags.match ? "Теги HMAC совпадают" : "Теги HMAC различаются",
        tags.match ? "check-result passed" : "check-result failed"),
      block("p", "Получен в X-Webhook-Signature"),
      block("pre", tags.received, "hmac-tag"),
      block("p", "Вычислен Shop по полученному телу"),
      block("pre", tags.computed, "hmac-tag")
    );
    panel.append(comparison);
  }
  const received = exchange.request;
  if (received && received.fingerprint) panel.append(block("p", "SHA-256 полученного тела: " + received.fingerprint, "fingerprint"));
  const signed = item.sender;
  if (signed && received && signed.fingerprint !== received.fingerprint) {
    const before = signed.body && signed.body.amount_rub;
    const after = received.body && received.body.amount_rub;
    const change = before != null && after != null && before !== after ? " · amount_rub: " + before + " → " + after : "";
    panel.append(block("p", "SHA-256 подписанного тела: " + signed.fingerprint + change, "failed fingerprint"));
    if (signed.body) panel.append(disclosure("JSON до изменения", block("pre", pretty(signed.body))));
  }
  if (exchange.age_ms != null) {
    const age = (exchange.age_ms / 1000).toLocaleString("ru-RU", {maximumFractionDigits: 3});
    panel.append(block("p", "Проверка в " + new Date(exchange.checked_at).toLocaleTimeString() +
      " · возраст " + age + " с · допускается 0–" + exchange.max_age_seconds + " с"));
  }

  const list = block("ol", "", "exchange-checks");
  exchange.checks.forEach(check => {
    const line = document.createElement("li");
    line.append(block("span", checks[check.name] || check.name));
    line.append(block("span", checkResults[check.status] || check.status, "check-result " + check.status));
    list.append(line);
  });
  panel.append(list);

  const event = received && received.body;
  if (event && exchange.reason === "accepted") firstDelivery.set(event.event_id, exchange);
  if (event && exchange.reason === "duplicate" && firstDelivery.has(event.event_id)) {
    const first = firstDelivery.get(event.event_id);
    const comparison = block("div", "", "trace-wire");
    comparison.append(block("pre", "Первый приём · " + first.request_id + "\nSHA-256: " + first.request.fingerprint, "fingerprint"));
    comparison.append(block("pre", "Повтор · " + exchange.request_id + "\nSHA-256: " + exchange.request.fingerprint, "fingerprint"));
    panel.append(comparison);
  }
  return disclosure("Проверки Shop", panel);
}

function show(item) {
  const group = block("div", "", "trace-group");
  const exchange = item.exchange;
  const direct = item.action === "fixture" && exchange;
  const actor = (item.action === "fixture" ? "Демосервис" : "Оператор") + " → " + item.service;
  const orderStatus = item.response && item.response.status;
  const showState = item.action === "create" || item.action === "read" || item.action === "confirm";
  const details = direct || {...item, reason: showState ? orderStatus : item.reason};
  const top = httpRow(actor, details, item.request, item.action === "audit" ? "Записи аудита этой попытки" : "");
  if (direct && exchange.checks) top.append(verification(item, exchange));
  if (item.action === "confirm" && exchange && exchange.request) {
    const saved = exchange.request;
    const details = block("pre", "X-Webhook-Timestamp: " + saved.timestamp + "\nSHA-256: " + saved.fingerprint +
      "\n" + pretty(saved.body), "fingerprint");
    top.append(disclosure("Событие, сохранённое Provider", details));
  }
  if (item.detail_unavailable) top.append(block("p", "Сервис не вернул детали этой попытки.", "full-route"));
  group.append(top);

  if (exchange && (item.action === "register" || item.action === "deliver")) {
    const link = item.action === "register" ? "Shop → Provider" : "Provider → Shop";
    const inner = httpRow(link, exchange, exchange.request && exchange.request.body);
    inner.classList.add("nested");
    if (exchange.checks) inner.append(verification(item, exchange));
    group.append(inner);
  }
  trace.append(group);
}

async function execute(path, payload) {
  if (busy) return;
  busy = true;
  const controls = [...document.querySelectorAll("button, input, select")];
  controls.forEach(node => { node.disabled = true; });
  by("notice").className = "notice";
  by("notice").textContent = "Выполняется…";
  try {
    const response = await fetch(path, {
      method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(payload)
    });
    const result = await response.json();
    if (result.state && (response.ok || path === "/api/run")) saveOrder(result.state);
    (result.traces || []).forEach(show);
    if (!response.ok) throw new Error(result.error || "Запрос завершился ошибкой");
    by("notice").textContent = "Завершено" + (state.delivery ? " · " + state.delivery : "");
  } catch (error) {
    by("notice").className = "notice error";
    by("notice").textContent = error.message;
  } finally {
    busy = false;
    controls.forEach(node => { node.disabled = false; });
    refresh();
  }
}

document.querySelectorAll("[data-run]").forEach(button => button.addEventListener("click", () => {
  if (busy || !amount.reportValidity()) return;
  trace.replaceChildren();
  firstDelivery.clear();
  execute("/api/run", {scenario: button.dataset.run, state: {amount_rub: Number(amount.value)}});
}));
by("manual").addEventListener("submit", event => {
  event.preventDefault();
  execute("/api/step", {scenario: fixture.value, action: action.value,
    state: action.value === "create" ? {amount_rub: Number(amount.value)} : draft()});
});
by("clear").addEventListener("click", () => {
  trace.replaceChildren();
  firstDelivery.clear();
});
orderList.addEventListener("change", () => loadOrder(orders.get(orderList.value) || {}));
idFields.order_id.addEventListener("input", () => {
  const typed = idFields.order_id.value;
  const saved = orders.get(typed.trim().toLowerCase());
  loadOrder(saved || {});
  idFields.order_id.value = typed;
  refresh();
});
idFields.payment_id.addEventListener("input", () => {
  idFields.event_id.value = "";
  refresh();
});
for (const field of [amount, action, fixture, idFields.event_id]) field.addEventListener("input", refresh);
refresh();
