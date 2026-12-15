/* Export Proceeds Radar — the local interface.
 *
 * Every rule lives in the Go package behind /api: due dates, stages, nudges,
 * the mapping checks. This file draws the answers. The one sum it does itself
 * — how much of a remittance the form still leaves unmapped — is done in
 * BigInt minor units, never in floats.
 *
 * Everything is built with createElement and textContent: a buyer name or a
 * note is whatever the exporter typed, and it goes into the page as text. */
(function () {
  "use strict";

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }
  function cell(row, text, className) { var td = el("td", className, text); row.appendChild(td); return td; }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); window.scrollTo(0, 0); }

  function api(method, path, body, raw) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = raw ? "text/csv" : "application/json";
      options.body = raw ? body : JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  /* money in minor units, as BigInt, for the one running total the form shows */
  function minor(text) {
    var s = String(text || "").replace(/[ ,_]/g, "");
    var m = /^(-?)(\d*)(?:\.(\d{1,2}))?$/.exec(s);
    if (!m || (m[2] === "" && !m[3])) return null;
    var v = BigInt(m[2] || "0") * 100n + BigInt(((m[3] || "") + "00").slice(0, 2));
    return m[1] ? -v : v;
  }
  function major(v) {
    var neg = v < 0n; if (neg) v = -v;
    var cents = String(v % 100n); if (cents.length < 2) cents = "0" + cents;
    return (neg ? "-" : "") + (v / 100n).toString().replace(/\B(?=(\d{3})+(?!\d))/g, ",") + "." + cents;
  }
  function fmt(text) { var v = minor(text); return v === null ? String(text) : major(v); }

  var state = null;
  var editingBill = "";
  var editingRem = "";

  var stageLabel = {
    overdue: "Overdue", urgent: "Due very soon", watch: "Watch", open: "Open",
    closing: "Realised — close it", closed: "Closed"
  };
  var stageLevel = { overdue: "red", urgent: "red", watch: "amber", open: "green", closing: "amber", closed: "grey" };

  /* ---------- tabs ---------- */
  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.getAttribute("data-tab")); }); });

  /* ---------- load ---------- */
  function load() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      byId("data-file").textContent = s.dataFile;
      byId("data-file-full").textContent = s.dataFile;
      if (!byId("asof").value) byId("asof").value = s.today;
      drawBills(); drawRemittances(); drawSettings(); drawAllocLines(currentLines());
      return loadRadar();
    }).catch(fail);
  }

  function loadRadar() {
    var asOf = byId("asof").value;
    var q = asOf ? "?asOf=" + encodeURIComponent(asOf) : "";
    byId("radar-csv").setAttribute("href", "api/radar.csv" + q);
    return api("GET", "api/radar" + q).then(drawRadar).catch(fail);
  }
  byId("asof").addEventListener("change", loadRadar);

  /* ---------- radar ---------- */
  function drawRadar(r) {
    var counts = byId("counts"); clear(counts);
    ["overdue", "urgent", "watch", "open", "closing", "closed"].forEach(function (st) {
      var c = el("div", "c " + stageLevel[st]);
      c.appendChild(el("div", "n", r.summary.counts[st] || 0));
      c.appendChild(el("div", "l", stageLabel[st]));
      counts.appendChild(c);
    });

    var list = byId("nudges"); clear(list);
    if (!r.nudges.length) list.appendChild(el("li", "", "Nothing needs doing on this date."));
    r.nudges.forEach(function (n) {
      var li = el("li", n.level);
      li.appendChild(el("span", "ref", (n.kind === "remittance" ? "IRM " : "SB ") + n.ref));
      li.appendChild(document.createTextNode(n.message));
      list.appendChild(li);
    });

    var body = byId("radar-table").querySelector("tbody"); clear(body);
    byId("radar-empty").hidden = r.rows.length > 0;
    r.rows.forEach(function (row) {
      var tr = el("tr", row.stage === "overdue" ? "gone" : "");
      cell(tr, "").appendChild(el("span", "chip " + row.level, stageLabel[row.stage]));
      var sb = cell(tr, row.bill.id, "mono");
      sb.appendChild(el("span", "sub2", "exported " + row.exportDate));
      var buyer = cell(tr, row.bill.buyer || "—");
      if (row.bill.country) buyer.appendChild(el("span", "sub2", row.bill.country));
      var due = cell(tr, row.dueDate, "mono");
      due.appendChild(el("span", "sub2", row.dueBasis));
      if (row.periodUnsettled) due.appendChild(el("span", "sub2 warn", "period unconfirmed — check with your AD bank"));
      cell(tr, row.outstanding === "0.00" ? "" : row.daysToDue, "num");
      cell(tr, row.bill.currency + " " + fmt(row.expected), "num");
      var real = cell(tr, "");
      var bar = el("span", "bar"); bar.appendChild(el("i", "w" + Math.round(row.percent / 10)));
      real.appendChild(bar); real.appendChild(document.createTextNode(row.percent + "%"));
      if (row.realisedOn) real.appendChild(el("span", "sub2", "on " + row.realisedOn + (row.realisedLate ? " (late)" : "")));
      cell(tr, fmt(row.outstanding), "num");
      var close = row.outstanding !== "0.00" ? "—" :
        (row.bill.ebrcNumber ? "eBRC ✓" : "eBRC ✗") + " · " + (row.bill.bankClosed ? "EDPMS ✓" : "EDPMS ✗");
      cell(tr, close, "mono");
      body.appendChild(tr);
    });

    var head = byId("exposure-head"); clear(head);
    ["Currency", "Bills", "Expected", "Realised", "Outstanding", "Overdue"].concat(state.buckets, ["Unmapped receipts"]).forEach(function (h, i) {
      head.appendChild(el("th", i > 0 ? "num" : "", h));
    });
    var eb = byId("exposure-table").querySelector("tbody"); clear(eb);
    r.summary.exposures.forEach(function (e) {
      var tr = el("tr");
      cell(tr, e.currency, "mono"); cell(tr, e.bills, "num");
      [e.expected, e.realised, e.outstanding, e.overdue].concat(e.ageing, [e.unmapped]).forEach(function (v) { cell(tr, fmt(v), "num"); });
      eb.appendChild(tr);
    });
  }

  /* ---------- bills ---------- */
  var billFields = {
    port: "b-port", number: "b-number", date: "b-date", exportDate: "b-export", buyer: "b-buyer",
    country: "b-country", currency: "b-currency", value: "b-value", reduced: "b-reduced",
    extendedTo: "b-extended", adBank: "b-bank", ebrcNumber: "b-ebrc", ebrcDate: "b-ebrcdate", notes: "b-notes"
  };

  function fillBill(b) {
    editingBill = b ? b.id : "";
    Object.keys(billFields).forEach(function (k) { byId(billFields[k]).value = b ? (b[k] || "") : ""; });
    byId("b-months").value = b && b.realisationMonths ? b.realisationMonths : "";
    byId("b-closed").checked = !!(b && b.bankClosed);
    byId("bill-title").textContent = b ? "Edit shipping bill " + b.id : "Add a shipping bill";
  }

  byId("bill-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var bill = {};
    Object.keys(billFields).forEach(function (k) { bill[k] = byId(billFields[k]).value.trim(); });
    bill.reduced = bill.reduced || "0";
    bill.realisationMonths = parseInt(byId("b-months").value, 10) || 0;
    bill.bankClosed = byId("b-closed").checked;
    api("PUT", "api/bill", { bill: bill, previousId: editingBill }).then(function (saved) {
      fillBill(null);
      return load().then(function () { flash("Saved shipping bill " + saved.id + ".", "ok"); });
    }).catch(fail);
  });
  byId("bill-new").addEventListener("click", function () { fillBill(null); flash(""); });

  function drawBills() {
    var body = byId("bill-table").querySelector("tbody"); clear(body);
    state.bills.forEach(function (b) {
      var tr = el("tr");
      cell(tr, b.id, "mono");
      cell(tr, b.exportDate || b.date, "mono");
      var d = state.dueDates[b.id];
      var bdue = cell(tr, d ? d.due : "", "mono");
      if (d && d.unsettled) bdue.appendChild(el("span", "sub2 warn", "period unconfirmed"));
      cell(tr, b.buyer || "—");
      cell(tr, b.currency + " " + fmt(b.value), "num");
      cell(tr, b.ebrcNumber || "—", "mono");
      var acts = cell(tr, "", "acts");
      var edit = el("button", "", "Edit"); edit.type = "button";
      edit.addEventListener("click", function () { fillBill(b); window.scrollTo(0, byId("panel-bills").offsetTop - 60); });
      var del = el("button", "danger", "Delete"); del.type = "button";
      del.addEventListener("click", function () {
        if (!window.confirm("Delete shipping bill " + b.id + "?")) return;
        api("DELETE", "api/bill?id=" + encodeURIComponent(b.id)).then(load).catch(fail);
      });
      acts.appendChild(edit); acts.appendChild(document.createTextNode(" ")); acts.appendChild(del);
      body.appendChild(tr);
    });
  }

  /* ---------- remittances ---------- */
  function currentLines() {
    return Array.prototype.map.call(document.querySelectorAll("#alloc-lines .line"), function (line) {
      return { billId: line.querySelector("select").value, amount: line.querySelector("input").value.trim() };
    });
  }

  function drawAllocLines(lines) {
    var box = byId("alloc-lines"); clear(box);
    var cur = byId("r-currency").value.trim().toUpperCase();
    lines.forEach(function (a, i) {
      var line = el("div", "line");
      var sel = el("select"); sel.setAttribute("aria-label", "Shipping bill for line " + (i + 1));
      sel.appendChild(el("option", "", "— choose a shipping bill —")).value = "";
      state.bills.forEach(function (b) {
        if (cur && b.currency !== cur && b.id !== a.billId) return;
        var o = el("option", "", b.id + " · " + (b.buyer || "") + " · " + b.currency + " " + fmt(b.value));
        o.value = b.id; sel.appendChild(o);
      });
      sel.value = a.billId || "";
      var amt = el("input"); amt.type = "text"; amt.inputMode = "decimal"; amt.value = a.amount || "";
      amt.setAttribute("aria-label", "Amount for line " + (i + 1));
      amt.addEventListener("input", showLeft);
      var rm = el("button", "danger", "Remove"); rm.type = "button";
      rm.addEventListener("click", function () { line.remove(); showLeft(); });
      line.appendChild(sel); line.appendChild(amt); line.appendChild(rm);
      box.appendChild(line);
    });
    showLeft();
  }

  function showLeft() {
    var total = minor(byId("r-amount").value);
    var note = byId("alloc-left");
    if (total === null) { note.textContent = ""; return; }
    var left = total;
    currentLines().forEach(function (a) { var v = minor(a.amount); if (v !== null) left -= v; });
    note.textContent = left === 0n ? "Fully mapped." :
      (left > 0n ? major(left) + " not yet mapped." : major(-left) + " more mapped than the remittance holds.");
  }
  byId("r-amount").addEventListener("input", showLeft);
  byId("r-currency").addEventListener("change", function () { drawAllocLines(currentLines()); });
  byId("alloc-add").addEventListener("click", function () { drawAllocLines(currentLines().concat([{ billId: "", amount: "" }])); });

  function remFromForm() {
    return {
      id: byId("r-id").value.trim(), date: byId("r-date").value, remitter: byId("r-remitter").value.trim(),
      currency: byId("r-currency").value.trim(), amount: byId("r-amount").value.trim(), notes: byId("r-notes").value.trim(),
      allocations: currentLines().filter(function (a) { return a.billId || a.amount; })
    };
  }

  function fillRem(r) {
    editingRem = r ? r.id : "";
    byId("r-id").value = r ? r.id : ""; byId("r-date").value = r ? r.date : "";
    byId("r-remitter").value = r ? r.remitter : ""; byId("r-currency").value = r ? r.currency : "";
    byId("r-amount").value = r ? r.amount : ""; byId("r-notes").value = r ? r.notes : "";
    byId("rem-title").textContent = r ? "Edit remittance " + r.id : "Record an inward remittance";
    drawAllocLines(r ? r.allocations : []);
  }

  function saveRem() {
    return api("PUT", "api/remittance", { remittance: remFromForm(), previousId: editingRem });
  }

  byId("rem-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    saveRem().then(function (saved) {
      fillRem(null);
      return load().then(function () { flash("Saved remittance " + saved.id + ".", "ok"); });
    }).catch(fail);
  });
  byId("rem-new").addEventListener("click", function () { fillRem(null); flash(""); });

  // Suggest saves what is in the form first (so the server knows what is
  // already mapped), then appends the proposed lines for the exporter to check
  // and save. Nothing proposed is saved until they press Save.
  byId("alloc-suggest").addEventListener("click", function () {
    saveRem().then(function (saved) {
      editingRem = saved.id;
      return api("GET", "api/suggest?remittance=" + encodeURIComponent(saved.id)).then(function (s) {
        return load().then(function () {
          var rem = null;
          state.remittances.forEach(function (x) { if (x.id === saved.id) rem = x; });
          fillRem(rem);
          drawAllocLines(rem.allocations.concat(s.allocations));
          flash(s.allocations.length ? "Proposed " + s.allocations.length + " line(s), oldest due first. Check them, then Save remittance." +
            (s.left !== "0.00" ? " " + fmt(s.left) + " has no bill with room left." : "")
            : "No open shipping bill in " + saved.currency + " has room left.", "ok");
        });
      });
    }).catch(fail);
  });

  function drawRemittances() {
    var body = byId("rem-table").querySelector("tbody"); clear(body);
    state.remittances.forEach(function (r) {
      var tr = el("tr");
      cell(tr, r.id, "mono"); cell(tr, r.date, "mono"); cell(tr, r.remitter || "—");
      cell(tr, r.currency + " " + fmt(r.amount), "num");
      cell(tr, r.allocations.map(function (a) { return a.billId + " (" + fmt(a.amount) + ")"; }).join(", ") || "—", "mono");
      cell(tr, fmt(r.unallocated), "num");
      var acts = cell(tr, "", "acts");
      var edit = el("button", "", "Edit"); edit.type = "button";
      edit.addEventListener("click", function () { fillRem(r); window.scrollTo(0, byId("panel-remits").offsetTop - 60); });
      var del = el("button", "danger", "Delete"); del.type = "button";
      del.addEventListener("click", function () {
        if (!window.confirm("Delete remittance " + r.id + " and its mapping?")) return;
        api("DELETE", "api/remittance?id=" + encodeURIComponent(r.id)).then(load).catch(fail);
      });
      acts.appendChild(edit); acts.appendChild(document.createTextNode(" ")); acts.appendChild(del);
      body.appendChild(tr);
    });
  }

  /* ---------- settings & data ---------- */
  function drawSettings() {
    byId("s-exporter").value = state.settings.exporter || "";
    byId("s-iec").value = state.settings.iec || "";
    byId("s-months").value = state.settings.realisationMonths;
    byId("s-months-inr").value = state.settings.realisationMonthsINR;
    byId("s-tiers").value = state.settings.tiers.join(", ");
    byId("default-months").textContent = state.defaults.realisationMonths;
    byId("default-months-inr").textContent = state.defaults.realisationMonthsINR;
  }

  byId("settings-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var tiers = byId("s-tiers").value.split(/[ ,]+/).filter(Boolean).map(function (t) { return parseInt(t, 10); });
    if (tiers.some(isNaN)) { fail(new Error("Reminder points must be whole numbers of days.")); return; }
    api("PUT", "api/settings", {
      exporter: byId("s-exporter").value, iec: byId("s-iec").value,
      realisationMonths: parseInt(byId("s-months").value, 10) || 0,
      realisationMonthsINR: parseInt(byId("s-months-inr").value, 10) || 0, tiers: tiers
    }).then(function () { return load(); }).then(function () { flash("Settings saved.", "ok"); }).catch(fail);
  });

  byId("import-file").addEventListener("change", function (ev) {
    var file = ev.target.files[0];
    if (!file) return;
    file.text().then(function (text) { return api("POST", "api/bills.csv", text, true); }).then(function (out) {
      var box = byId("import-report"); clear(box);
      box.appendChild(el("p", "hint", "Read " + out.read + " shipping bill(s); the register now holds " + out.bills + "."));
      if (out.warnings.length) {
        var ul = el("ul");
        out.warnings.forEach(function (w) { ul.appendChild(el("li", "", w)); });
        box.appendChild(ul);
      }
      ev.target.value = "";
      return load();
    }).catch(fail);
  });

  load();
})();
