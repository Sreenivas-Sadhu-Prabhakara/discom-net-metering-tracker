/* DISCOM Net-Metering Tracker — the local interface.
   Everything is same-origin: this talks only to /api on the loopback address
   the binary is listening on. There is no outbound request anywhere in here.
   Nodes are built with createElement and textContent rather than innerHTML:
   the data is a customer list typed by hand and it is never trusted as markup. */
(function () {
  "use strict";

  var state = { today: "", dataFile: "", profiles: [], board: [], counts: {}, kinds: [], template: null };
  var open = null;   // the application currently on screen, as /api/application returned it
  var draft = null;  // the profile being edited

  // ---------- small helpers ----------

  function el(id) { return document.getElementById(id); }

  function h(tag, attrs, kids) {
    var node = document.createElement(tag);
    if (attrs) {
      Object.keys(attrs).forEach(function (key) {
        if (key === "text") { node.textContent = attrs[key]; return; }
        if (attrs[key] === null || attrs[key] === undefined || attrs[key] === false) { return; }
        node.setAttribute(key, attrs[key] === true ? "" : String(attrs[key]));
      });
    }
    (kids || []).forEach(function (kid) {
      if (kid === null || kid === undefined) { return; }
      node.appendChild(typeof kid === "string" ? document.createTextNode(kid) : kid);
    });
    return node;
  }

  function clear(node) { while (node.firstChild) { node.removeChild(node.firstChild); } }

  function flash(message, level) {
    var box = el("flash");
    box.textContent = message;
    box.setAttribute("data-level", level || "");
    box.hidden = !message;
    if (message) { box.scrollIntoView({ block: "nearest" }); }
  }

  function api(method, path, body) {
    var init = { method: method, headers: { "Accept": "application/json" } };
    if (body !== undefined) {
      init.headers["Content-Type"] = "application/json";
      init.body = JSON.stringify(body);
    }
    return fetch(path, init).then(function (response) {
      return response.text().then(function (raw) {
        var parsed = null;
        try { parsed = raw ? JSON.parse(raw) : null; } catch (e) { parsed = null; }
        if (!response.ok) {
          // A failure is never allowed to look like a success: if the body is
          // not even readable, say that rather than carrying on with nothing.
          throw new Error((parsed && parsed.error) || ("the tool answered " + response.status + " and the reply could not be read"));
        }
        if (parsed === null) { throw new Error("the tool's reply could not be read"); }
        return parsed;
      });
    });
  }

  function asOf() { return el("asof").value || ""; }
  function qs(extra) {
    var query = "asOf=" + encodeURIComponent(asOf());
    return extra ? query + "&" + extra : query;
  }

  // Rupees typed by hand into whole paise, by splitting the string. No
  // floating point touches money anywhere in this tool, here or in the binary.
  function toPaise(text) {
    var trimmed = String(text == null ? "" : text).trim().replace(/[₹,\s]/g, "");
    if (trimmed === "") { return null; }
    if (!/^-?\d*(\.\d{0,2})?$/.test(trimmed) || trimmed === "-" || trimmed === ".") { return undefined; }
    var negative = trimmed.charAt(0) === "-";
    if (negative) { trimmed = trimmed.slice(1); }
    var parts = trimmed.split(".");
    var whole = parts[0] === "" ? "0" : parts[0];
    var fraction = (parts[1] || "") + "00";
    var paise = parseInt(whole, 10) * 100 + parseInt(fraction.slice(0, 2), 10);
    return negative ? -paise : paise;
  }

  function fromPaise(paise) {
    if (paise === null || paise === undefined) { return ""; }
    var sign = paise < 0 ? "-" : "";
    var value = Math.abs(paise);
    return sign + Math.floor(value / 100) + "." + String(value % 100).padStart(2, "0");
  }

  function verdictClass(verdict) {
    if (verdict === "SLA breached") { return "red"; }
    if (verdict === "no SLA set" || verdict === "no record for this stage") { return "amber"; }
    if (verdict === "within the SLA" || verdict === "inside the SLA so far") { return "green"; }
    return "";
  }

  function stageClass(stage) {
    if (stage.verdict === "SLA breached") { return "stage breach"; }
    if (stage.state === "skipped") { return "stage gap"; }
    if (stage.verdict === "no SLA set") { return "stage nosla"; }
    if (stage.state === "completed") { return "stage done"; }
    if (stage.state === "in progress") { return "stage live"; }
    return "stage";
  }

  function dash(value) { return value ? value : "—"; }

  // ---------- tabs ----------

  var tabs = Array.prototype.slice.call(document.querySelectorAll(".tabs button"));
  function showTab(name) {
    tabs.forEach(function (button) {
      button.setAttribute("aria-pressed", button.getAttribute("data-tab") === name ? "true" : "false");
    });
    ["board", "one", "new", "profile", "data"].forEach(function (key) {
      el("panel-" + key).hidden = key !== name;
    });
  }
  tabs.forEach(function (button) {
    button.addEventListener("click", function () { showTab(button.getAttribute("data-tab")); });
  });

  // ---------- the board ----------

  function renderCounts() {
    var counts = state.counts || {};
    var strip = el("counts");
    clear(strip);
    [
      ["Connections", counts.applications || 0, "grey"],
      ["SLA breaches", counts.breaches || 0, "red"],
      ["Stages with no SLA set", counts.noSla || 0, "amber"],
      ["Stages with no record", counts.skipped || 0, "amber"],
      ["Waiting on you", counts.waitingOnYou || 0, "grey"],
      ["Unconfirmed figures", counts.draft || 0, "amber"],
      ["Complete", counts.completed || 0, "green"]
    ].forEach(function (row) {
      strip.appendChild(h("div", { "class": "c " + row[2] }, [
        h("div", { "class": "n", text: String(row[1]) }),
        h("div", { "class": "l", text: row[0] })
      ]));
    });
    if (counts.unresolved) {
      strip.appendChild(h("div", { "class": "c red" }, [
        h("div", { "class": "n", text: String(counts.unresolved) }),
        h("div", { "class": "l", text: "Cannot be computed" })
      ]));
    }
  }

  function renderBoard() {
    var body = el("board-table").tBodies[0];
    clear(body);
    el("board-empty").hidden = state.board.length > 0;
    el("board-table").hidden = state.board.length === 0;

    state.board.forEach(function (row) {
      var broken = (row.warnings || []).length > 0 && (row.stages || []).length === 0;
      var findings = [];
      if (broken) { findings.push(h("span", { "class": "chip red", text: "no status" })); }
      if (row.breaches) { findings.push(h("span", { "class": "chip red", text: row.breaches + " breached" })); }
      if (row.noSla) { findings.push(h("span", { "class": "chip amber", text: row.noSla + " no SLA" })); }
      if (row.skipped) { findings.push(h("span", { "class": "chip amber", text: row.skipped + " no record" })); }
      if (row.draft && !broken) { findings.push(h("span", { "class": "chip amber", text: "DRAFT" })); }
      if (row.completed) { findings.push(h("span", { "class": "chip green", text: "complete" })); }
      if (!findings.length) { findings.push(h("span", { "class": "chip", text: "nothing to report" })); }

      var openButton = h("button", { type: "button", text: "Open" });
      openButton.addEventListener("click", function () { el("app-pick").value = row.id; openApplication(row.id); });

      body.appendChild(h("tr", { "class": broken || row.breaches ? "bad" : null }, [
        h("td", { "class": "mono", text: row.reference }),
        h("td", {}, [
          document.createTextNode(dash(row.customer && row.customer.name)),
          h("span", { "class": "sub2", text: (row.customer && row.customer.consumerNumber) || "" })
        ]),
        h("td", { text: dash(row.profile) }),
        h("td", { text: broken ? "—" : (row.currentName || (row.completed ? "all stages complete" : "not started")) }),
        h("td", { text: broken ? "—" : (row.holder ? (row.holder === "discom" ? "the DISCOM" : "you") : "—") }),
        h("td", { "class": "num", text: broken ? "—" : String(row.discomDays) }),
        h("td", { "class": "num", text: broken ? "—" : String(row.applicantDays) }),
        h("td", {}, findings),
        h("td", { "class": "acts" }, [openButton])
      ]));
    });
  }

  function renderPickers() {
    var pick = el("app-pick");
    var current = pick.value;
    clear(pick);
    pick.appendChild(h("option", { value: "", text: state.board.length ? "— pick one —" : "— none yet —" }));
    state.board.forEach(function (row) {
      pick.appendChild(h("option", { value: row.id, text: row.reference + " · " + ((row.customer && row.customer.name) || "no name") }));
    });
    pick.value = current && state.board.some(function (row) { return row.id === current; }) ? current : "";

    var profiles = el("n-profile");
    var chosen = profiles.value;
    clear(profiles);
    profiles.appendChild(h("option", { value: "", text: state.profiles.length ? "— pick a DISCOM —" : "— no profile entered yet —" }));
    state.profiles.forEach(function (profile) {
      profiles.appendChild(h("option", { value: profile.name, text: profile.name }));
    });
    profiles.value = chosen && state.profiles.some(function (p) { return p.name === chosen; }) ? chosen : "";
  }

  function renderProfileList() {
    var list = el("profile-list");
    clear(list);
    if (!state.profiles.length) {
      list.appendChild(h("p", { "class": "empty", text: "No profile entered yet. Nothing is seeded: start from the empty shape and type your licensee's own stages into it." }));
      return;
    }
    var grid = h("div", { "class": "plist" });
    state.profiles.forEach(function (profile) {
      var unconfirmed = (profile.stages || []).filter(function (stage) {
        return (stage.slaDays !== null && stage.slaDays !== undefined && (!stage.slaConfirmed || !stage.slaSource)) ||
          (stage.feePaise !== null && stage.feePaise !== undefined && (!stage.feeConfirmed || !stage.feeSource));
      }).length;
      var editButton = h("button", { type: "button", text: "Edit" });
      editButton.addEventListener("click", function () { loadDraft(profile); });
      var dropButton = h("button", { type: "button", "class": "danger", text: "Remove" });
      dropButton.addEventListener("click", function () { removeProfile(profile.name); });

      grid.appendChild(h("div", { "class": "pcard" }, [
        h("h4", { text: profile.name }),
        h("p", { text: (profile.stages || []).length + " stages · " + (profile.state || "state not given") +
          (unconfirmed ? " · " + unconfirmed + " figure(s) unconfirmed" : " · every figure confirmed") }),
        h("div", { "class": "acts" }, [editButton, dropButton])
      ]));
    });
    list.appendChild(grid);
  }

  function renderKinds() {
    var select = el("ev-kind");
    clear(select);
    state.kinds.forEach(function (kind) {
      select.appendChild(h("option", { value: kind.kind, text: kind.label }));
    });
  }

  // ---------- one application ----------

  function renderApplication() {
    el("one-empty").hidden = !!open;
    el("one-body").hidden = !open;
    if (!open) { return; }

    var summary = open.summary;
    el("one-title").textContent = "Application " + open.application.reference +
      " · " + (open.application.customer.name || "no name recorded") + " · " + summary.profile;

    var draftBox = el("one-draft");
    clear(draftBox);
    if (summary.draft) {
      var rows = (summary.unverified || []).map(function (figure) {
        return h("li", { text: figure.stageName + " — " + figure.field + " of " + figure.value +
          (figure.source ? " (source given: " + figure.source + ", not yet confirmed)" : " (no source given)") });
      });
      draftBox.appendChild(h("div", { "class": "banner red" }, [
        h("strong", { text: "DRAFT — findings below are provisional." }),
        document.createTextNode(" At least one figure this application is judged against has no source, or has one you have not confirmed against the licensee's current procedure. Confirm each figure on the profile before relying on a breach finding or sending it to anybody."),
        rows.length ? h("ul", {}, rows) : null
      ]));
    }

    var warnBox = el("one-warnings");
    clear(warnBox);
    (summary.warnings || []).forEach(function (warning) {
      warnBox.appendChild(h("div", { "class": "banner red", text: warning }));
    });

    var headline = el("one-headline");
    clear(headline);
    headline.appendChild(h("div", { "class": "k", text: "Where it stands on " + summary.asOf }));
    headline.appendChild(h("div", { "class": "v", text: summary.completed ? "All stages complete"
      : (summary.currentName || "Not started") }));
    headline.appendChild(h("div", { "class": "sub", text:
      (summary.holder ? "The ball is in " + (summary.holder === "discom" ? "the DISCOM's" : "your") + " court. " : "") +
      summary.discomDays + " days counted against the DISCOM, " + summary.applicantDays +
      " against you, across all stages. " +
      (summary.breaches ? summary.breaches + " stage(s) past the licensee's own timeline. " : "") +
      (summary.noSla ? summary.noSla + " stage(s) have no SLA entered and cannot be judged. " : "") +
      (summary.feePaise ? "Fees on the profile total ₹" + fromPaise(summary.feePaise) +
        (summary.feeComplete ? "." : " so far — at least one stage has no fee entered.") : "") }));

    var stages = el("one-stages");
    clear(stages);
    (summary.stages || []).forEach(function (stage) { stages.appendChild(stageCard(stage)); });

    renderStagePicker();
    renderHistory();
    renderContact();
    renderSend();
  }

  function stageCard(stage) {
    var detail = [];
    function pair(label, value, bad) {
      detail.push(h("div", {}, [h("dt", { text: label }), h("dd", { "class": bad ? "late" : null, text: value })]));
    }
    pair("State", stage.state);
    pair("Started", dash(stage.started));
    pair("Completed", dash(stage.completed));
    pair("Days " + (stage.against === "applicant" ? "you" : "DISCOM"),
      stage.state === "not reached" || stage.state === "skipped" ? "—" : String(stage.againstDays),
      stage.verdict === "SLA breached");
    pair("Days not counted", stage.state === "not reached" || stage.state === "skipped" ? "—" : String(stage.notCountedDays));
    pair("SLA", stage.slaSet ? stage.slaDays + " days" : "none entered");

    var docs = null;
    if ((stage.documents || []).length) {
      docs = h("div", { "class": "docs" }, [
        h("strong", { text: "Documents" }),
        h("ul", {}, stage.documents.map(function (doc) {
          return h("li", { "class": doc.extra ? "extra" : (doc.ready ? "ready" : null),
            text: (doc.ready ? "✓ " : "○ ") + doc.name + (doc.ready && doc.readyOn ? " — in hand " + doc.readyOn : "") +
              (doc.extra ? " (not on this stage's checklist)" : "") });
        }))
      ]);
    }

    return h("div", { "class": stageClass(stage) }, [
      h("div", { "class": "head" }, [
        h("span", { "class": "order", text: "#" + (stage.order + 1) }),
        h("span", { "class": "name", text: stage.name }),
        h("span", { "class": "chip " + verdictClass(stage.verdict), text: stage.verdict })
      ]),
      h("dl", {}, detail),
      h("p", { "class": "because", text: stage.because }),
      docs
    ]);
  }

  function renderStagePicker() {
    var select = el("ev-stage");
    clear(select);
    select.appendChild(h("option", { value: "", text: "— pick a stage —" }));
    (open.profile.stages || []).forEach(function (stage) {
      select.appendChild(h("option", { value: stage.key, text: stage.name }));
    });
  }

  function renderHistory() {
    var body = el("history-table").tBodies[0];
    clear(body);
    var rows = open.history || [];
    el("history-empty").hidden = rows.length > 0;
    el("history-table").hidden = rows.length === 0;

    rows.forEach(function (entry) {
      var classes = [];
      if (entry.superseded) { classes.push("superseded"); }
      if (entry.supersedes) { classes.push("correction"); }
      var detail = [];
      if (entry.document) { detail.push(entry.document); }
      if (entry.note) { detail.push(entry.note); }
      if (entry.by) { detail.push("entered by " + entry.by); }

      body.appendChild(h("tr", { "class": classes.join(" ") || null }, [
        h("td", { "class": "num", text: String(entry.seq) }),
        h("td", { "class": "what" }, [
          document.createTextNode(entry.kindLabel),
          entry.supersedes ? h("span", { "class": "sub2", text: "corrects entry " + entry.supersedes }) : null,
          entry.superseded ? h("span", { "class": "sub2", text: "superseded by a later correction" }) : null
        ]),
        h("td", { text: dash(entry.stageName) }),
        h("td", { "class": "mono", text: dash(entry.occurredOn) }),
        h("td", { "class": "when", text: dash(entry.recordedAt) }),
        h("td", { "class": "why", text: detail.join(" · ") })
      ]));
    });
  }

  function renderContact() {
    var customer = open.application.customer || {};
    el("c-name").value = customer.name || "";
    el("c-consumer").value = customer.consumerNumber || "";
    el("c-phone").value = customer.phone || "";
    el("c-capacity").value = customer.capacityWp ? String(customer.capacityWp) : "";
    el("c-address").value = customer.address || "";
  }

  function renderSend() {
    el("status-preview").textContent = open.message || "";
    var phone = String((open.application.customer && open.application.customer.phone) || "").replace(/\D/g, "");
    var link = el("wa-status");
    if (phone) {
      link.setAttribute("href", "https://wa.me/" + phone + "?text=" + encodeURIComponent(open.message || ""));
      link.removeAttribute("aria-disabled");
      el("wa-hint").textContent = "The WhatsApp button opens WhatsApp on this device with the update typed out, for you to read and send yourself. This tool sends nothing and never records anything as sent, because it has no way of knowing.";
    } else {
      link.setAttribute("href", "#");
      link.setAttribute("aria-disabled", "true");
      el("wa-hint").textContent = "No phone number recorded for this connection, so there is nothing to open WhatsApp with. Add one below if you want that button.";
    }
  }

  // ---------- profile editor ----------

  function blankStage() {
    return { key: "", name: "", startsWith: "discom", slaDays: null, slaSource: "", slaConfirmed: false,
      feePaise: null, feeSource: "", feeConfirmed: false, formRef: "", documents: [], note: "" };
  }

  function loadDraft(profile) {
    draft = JSON.parse(JSON.stringify(profile));
    draft.stages = draft.stages || [];
    el("p-name").value = draft.name || "";
    el("p-state").value = draft.state || "";
    el("p-source").value = draft.source || "";
    el("p-effective").value = draft.effectiveFrom || "";
    el("p-note").value = draft.note || "";
    el("editor-title").textContent = draft.name ? "Editing " + draft.name : "Enter or edit a profile";
    renderStageEditor();
    showTab("profile");
  }

  function readDraftHeader() {
    draft.name = el("p-name").value;
    draft.state = el("p-state").value;
    draft.source = el("p-source").value;
    draft.effectiveFrom = el("p-effective").value || null;
    draft.note = el("p-note").value;
  }

  function renderStageEditor() {
    var host = el("stage-editor");
    clear(host);
    if (!draft) { draft = { name: "", state: "", source: "", note: "", effectiveFrom: null, stages: [] }; }
    if (!draft.stages.length) {
      host.appendChild(h("p", { "class": "empty", text: "No stages yet. Add the stages your licensee's procedure sets out, in the order it sets them out." }));
    }
    draft.stages.forEach(function (stage, index) {
      host.appendChild(stageEditor(stage, index));
    });
  }

  function field(labelText, hintText, input) {
    return h("div", { "class": "field" }, [
      h("label", {}, [document.createTextNode(labelText), hintText ? h("span", { "class": "hint", text: " " + hintText }) : null]),
      h("div", { "class": "inp" }, [input])
    ]);
  }

  function stageEditor(stage, index) {
    var name = h("input", { type: "text", value: stage.name || "", placeholder: "the stage in the licensee's own words" });
    name.addEventListener("input", function () { stage.name = name.value; });

    var party = h("select");
    party.appendChild(h("option", { value: "discom", text: "the DISCOM (its clock)" }));
    party.appendChild(h("option", { value: "applicant", text: "you, the applicant or installer (your clock)" }));
    party.value = stage.startsWith || "discom";
    party.addEventListener("change", function () { stage.startsWith = party.value; });

    var sla = h("input", { type: "number", min: "0", step: "1",
      value: (stage.slaDays === null || stage.slaDays === undefined) ? "" : String(stage.slaDays),
      placeholder: "leave empty if the procedure gives none" });
    sla.addEventListener("input", function () {
      stage.slaDays = sla.value === "" ? null : parseInt(sla.value, 10);
      if (stage.slaDays !== null && isNaN(stage.slaDays)) { stage.slaDays = null; }
    });

    var slaSource = h("input", { type: "text", value: stage.slaSource || "",
      placeholder: "the regulation, schedule or circular, and its date" });
    slaSource.addEventListener("input", function () { stage.slaSource = slaSource.value; });

    var slaTick = h("input", { type: "checkbox" });
    slaTick.checked = !!stage.slaConfirmed;
    slaTick.addEventListener("change", function () { stage.slaConfirmed = slaTick.checked; renderStageEditor(); });

    var fee = h("input", { type: "text", value: fromPaise(stage.feePaise), placeholder: "rupees, e.g. 1250.00" });
    fee.addEventListener("input", function () {
      var paise = toPaise(fee.value);
      stage.feePaise = paise === undefined ? stage.feePaise : paise;
    });

    var feeSource = h("input", { type: "text", value: stage.feeSource || "", placeholder: "the tariff order or schedule of charges" });
    feeSource.addEventListener("input", function () { stage.feeSource = feeSource.value; });

    var feeTick = h("input", { type: "checkbox" });
    feeTick.checked = !!stage.feeConfirmed;
    feeTick.addEventListener("change", function () { stage.feeConfirmed = feeTick.checked; renderStageEditor(); });

    var form = h("input", { type: "text", value: stage.formRef || "", placeholder: "the form or annexure, in the licensee's own numbering" });
    form.addEventListener("input", function () { stage.formRef = form.value; });

    var docs = h("input", { type: "text", value: (stage.documents || []).join(", "), placeholder: "comma separated" });
    docs.addEventListener("input", function () {
      stage.documents = docs.value.split(",").map(function (item) { return item.trim(); }).filter(Boolean);
    });

    var remove = h("button", { type: "button", text: "Remove this stage" });
    remove.addEventListener("click", function () {
      readDraftHeader();
      draft.stages.splice(index, 1);
      renderStageEditor();
    });

    var slaUnconfirmed = stage.slaDays !== null && stage.slaDays !== undefined && !(stage.slaConfirmed && (stage.slaSource || "").trim());
    var feeUnconfirmed = stage.feePaise !== null && stage.feePaise !== undefined && !(stage.feeConfirmed && (stage.feeSource || "").trim());

    return h("div", { "class": "sedit" }, [
      h("div", { "class": "top" }, [h("span", { "class": "order", text: "Stage " + (index + 1) }), remove]),
      field("Stage name", "", name),
      field("The stage opens with", "whose clock runs while it is open", party),
      field("Days the procedure allows", "leave empty if it gives none — the tool will then say so rather than call it on time", sla),
      field("Where you read that number", "", slaSource),
      h("label", { "class": slaUnconfirmed ? "tick unconfirmed" : "tick" }, [slaTick,
        document.createTextNode("I have checked this timeline against the licensee's current procedure or the regulation behind it" +
          (slaUnconfirmed ? " — until this is ticked and a source is given, findings on this stage are stamped DRAFT" : ""))]),
      field("Fee at this stage", "in rupees; leave empty if there is none or you do not know it", fee),
      field("Where you read that fee", "", feeSource),
      h("label", { "class": feeUnconfirmed ? "tick unconfirmed" : "tick" }, [feeTick,
        document.createTextNode("I have checked this fee against the current schedule of charges" +
          (feeUnconfirmed ? " — until this is ticked and a source is given, it counts as unconfirmed" : ""))]),
      field("Form or annexure", "", form),
      field("Documents required", "", docs)
    ]);
  }

  // ---------- actions ----------

  function load() {
    return api("GET", "/api/state?" + qs()).then(function (data) {
      state = data;
      el("data-file").textContent = data.dataFile;
      el("data-file-2").textContent = data.dataFile;
      if (!el("asof").value) { el("asof").value = data.today; }
      renderCounts();
      renderBoard();
      renderPickers();
      renderProfileList();
      renderKinds();
      if (open) { return openApplication(open.application.id, true); }
      return null;
    }).catch(function (err) { flash("Could not read the register: " + err.message, "bad"); });
  }

  function openApplication(id, quiet) {
    if (!id) { open = null; renderApplication(); return Promise.resolve(); }
    return api("GET", "/api/application?" + qs("id=" + encodeURIComponent(id))).then(function (data) {
      open = data;
      renderApplication();
      if (!quiet) { showTab("one"); }
    }).catch(function (err) {
      open = null;
      renderApplication();
      flash("Could not open that application: " + err.message, "bad");
    });
  }

  function appendEvent(overrides) {
    if (!open) { return; }
    var supersedes = parseInt(el("ev-supersedes").value, 10);
    var body = {
      kind: el("ev-kind").value,
      stage: el("ev-stage").value,
      occurredOn: el("ev-date").value || null,
      document: el("ev-doc").value,
      note: el("ev-note").value,
      by: el("ev-by").value,
      supersedes: isNaN(supersedes) ? 0 : supersedes
    };
    Object.keys(overrides || {}).forEach(function (key) { body[key] = overrides[key]; });

    api("POST", "/api/event?id=" + encodeURIComponent(open.application.id), body).then(function (saved) {
      flash("Entry " + saved.seq + " appended. It cannot be edited or removed; correct it with a further entry if it is wrong.", "ok");
      el("ev-doc").value = "";
      el("ev-note").value = "";
      el("ev-supersedes").value = "";
      return load();
    }).catch(function (err) { flash("That entry was not recorded: " + err.message, "bad"); });
  }

  function addApplication() {
    var capacity = parseInt(el("n-capacity").value, 10);
    api("POST", "/api/application", {
      reference: el("n-ref").value,
      profile: el("n-profile").value,
      openedOn: el("n-opened").value || null,
      customer: {
        name: el("n-name").value,
        address: el("n-address").value,
        consumerNumber: el("n-consumer").value,
        phone: el("n-phone").value,
        capacityWp: isNaN(capacity) ? 0 : capacity
      }
    }).then(function (saved) {
      flash("Added " + saved.reference + ".", "ok");
      ["n-ref", "n-name", "n-address", "n-consumer", "n-phone", "n-capacity", "n-opened"].forEach(function (id) { el(id).value = ""; });
      return load().then(function () { el("app-pick").value = saved.id; return openApplication(saved.id); });
    }).catch(function (err) { flash("That connection was not added: " + err.message, "bad"); });
  }

  function saveContact() {
    if (!open) { return; }
    var capacity = parseInt(el("c-capacity").value, 10);
    api("PUT", "/api/customer?id=" + encodeURIComponent(open.application.id), {
      name: el("c-name").value,
      address: el("c-address").value,
      consumerNumber: el("c-consumer").value,
      phone: el("c-phone").value,
      capacityWp: isNaN(capacity) ? 0 : capacity
    }).then(function () {
      flash("Contact details corrected. The history is untouched.", "ok");
      return load();
    }).catch(function (err) { flash("Those details were not saved: " + err.message, "bad"); });
  }

  function saveProfile() {
    readDraftHeader();
    api("PUT", "/api/profile", draft).then(function (saved) {
      flash("Saved the " + saved.name + " profile.", "ok");
      draft = JSON.parse(JSON.stringify(saved));
      renderStageEditor();
      return load();
    }).catch(function (err) { flash("That profile was not saved: " + err.message, "bad"); });
  }

  function removeProfile(name) {
    api("DELETE", "/api/profile?name=" + encodeURIComponent(name)).then(function () {
      flash("Removed the " + name + " profile.", "ok");
      return load();
    }).catch(function (err) { flash("That profile was not removed: " + err.message, "bad"); });
  }

  // ---------- wiring ----------

  el("asof").addEventListener("change", function () { load(); });
  el("app-pick").addEventListener("change", function () { openApplication(el("app-pick").value); });
  el("ev-add").addEventListener("click", function () { appendEvent(null); });
  el("ev-void").addEventListener("click", function () {
    var seq = parseInt(el("ev-supersedes").value, 10);
    if (isNaN(seq) || seq < 1) {
      flash("Put the number of the entry you are voiding in \"corrects entry number\" first.", "bad");
      return;
    }
    appendEvent({ kind: "void", stage: "", occurredOn: null, document: "", supersedes: seq });
  });
  el("n-add").addEventListener("click", addApplication);
  el("c-save").addEventListener("click", saveContact);
  el("p-save").addEventListener("click", saveProfile);
  el("p-add-stage").addEventListener("click", function () {
    readDraftHeader();
    draft.stages.push(blankStage());
    renderStageEditor();
  });
  el("load-template").addEventListener("click", function () {
    loadDraft(JSON.parse(JSON.stringify(state.template)));
    flash("Loaded the empty shape. Every timeline, fee and form is blank: fill them from your licensee's own procedure, and rename or remove any stage it does not have.", "ok");
  });
  el("dl-template").addEventListener("click", function () { window.location.href = "/api/profile-template.json"; });
  el("dl-status").addEventListener("click", function () {
    if (!open) { return; }
    window.location.href = "/api/status.html?" + qs("id=" + encodeURIComponent(open.application.id));
  });
  el("copy-status").addEventListener("click", function () {
    if (!open) { return; }
    var preview = el("status-preview");
    preview.hidden = false;
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(open.message || "").then(function () {
        flash("Copied. Paste it wherever you send updates — nothing has been sent from here.", "ok");
      }, function () {
        flash("Could not reach the clipboard; the text is below, select and copy it.", "bad");
      });
      return;
    }
    flash("This browser gives no clipboard access; the text is below, select and copy it.", "bad");
  });

  renderStageEditor();
  renderApplication();
  load();
})();
