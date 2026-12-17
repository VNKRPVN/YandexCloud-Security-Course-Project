"use strict";
const by = id => document.getElementById(id);
const output = by("analysis-status");

function display(records) {
  const rows = records.map(record => {
    const row = document.createElement("tr");
    row.id = "audit-" + record.request_id;
    for (const value of [new Date(record.received_at).toLocaleString(), record.reason_code, record.request_id]) {
      const cell = document.createElement("td");
      cell.textContent = value;
      row.append(cell);
    }
    return row;
  });
  if (!rows.length) {
    const row = document.createElement("tr");
    const cell = document.createElement("td");
    cell.colSpan = 3;
    cell.textContent = "В выборке нет отклонённых сообщений.";
    row.append(cell);
    rows.push(row);
  }
  by("records").replaceChildren(...rows);
}

function showReferences(records, references) {
  const panel = by("used-records");
  const list = by("used-records-list");
  const byID = new Map(records.map(record => [record.request_id, record]));
  const items = references.filter(id => byID.has(id)).map(id => {
    const item = document.createElement("li");
    const link = document.createElement("a");
    const rowID = "audit-" + id;
    link.href = "#" + rowID;
    link.textContent = byID.get(id).reason_code + " · " + id;
    link.addEventListener("click", () => {
      if (!by(rowID)) display(records);
    });
    item.append(link);
    return item;
  });
  panel.hidden = items.length === 0;
  panel.open = false;
  by("used-records-label").textContent = "Записи из ответа · " + items.length;
  list.replaceChildren(...items);
}

async function update(command) {
  const buttons = [...document.querySelectorAll("button")];
  buttons.forEach(button => { button.disabled = true; });
  output.className = "notice";
  output.textContent = "Загрузка…";
  try {
    const response = await command();
    const result = await response.json();
    if (result.result) {
      display(result.result.records);
      by("analysis-id").textContent = "Запуск " + result.result.run_id;
    }
    if (!response.ok) throw new Error(result.error || "Запрос завершился ошибкой");
    if (Array.isArray(result)) {
      display(result);
    } else {
      display(result.records);
      showReferences(result.records, result.answer.request_ids || []);
      by("summary").textContent = result.answer.summary;
      by("analysis-id").textContent = "Запуск " + result.run_id;
      const tips = (result.answer.recommendations || []).map(text => {
        const item = document.createElement("li");
        item.textContent = text;
        return item;
      });
      by("recommendations").replaceChildren(...tips);
    }
    output.textContent = "";
  } catch (error) {
    output.className = "notice error";
    output.textContent = error.message;
  } finally {
    buttons.forEach(button => { button.disabled = false; });
  }
}

const refresh = () => update(() => fetch("/api/audit"));
by("refresh").addEventListener("click", refresh);
by("ask").addEventListener("submit", event => {
  event.preventDefault();
  by("summary").textContent = "Анализ выполняется…";
  by("recommendations").replaceChildren();
  by("analysis-id").textContent = "";
  showReferences([], []);
  update(() => fetch("/api/analysis", {method:"POST", headers:{"Content-Type":"application/json"},
    body:JSON.stringify({question:by("question").value})})).then(() => {
      if (output.classList.contains("error")) by("summary").textContent = "Ответ помощника не получен.";
    });
});
refresh();
