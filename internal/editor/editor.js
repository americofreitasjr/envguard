(function () {
  "use strict";
  var ICON = {
    eye: '<svg viewBox="0 0 24 24"><path d="M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0"/><circle cx="12" cy="12" r="3"/></svg>',
    eyeOff: '<svg viewBox="0 0 24 24"><path d="M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.747 10.747 0 0 1-1.444 2.49"/><path d="M14.084 14.158a3 3 0 0 1-4.242-4.242"/><path d="M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143"/><path d="m2 2 20 20"/></svg>',
    trash: '<svg viewBox="0 0 24 24"><path d="M3 6h18"/><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"/><path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/><path d="M10 11v6"/><path d="M14 11v6"/></svg>',
    gerar: '<svg viewBox="0 0 24 24"><rect x="4" y="4" width="16" height="16" rx="3"/><circle cx="9" cy="9" r=".8"/><circle cx="15" cy="15" r=".8"/><circle cx="15" cy="9" r=".8"/><circle cx="9" cy="15" r=".8"/></svg>',
    copiar: '<svg viewBox="0 0 24 24"><rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15V6a2 2 0 0 1 2-2h8"/></svg>',
    origem: '<svg viewBox="0 0 24 24"><path d="M14 4h6v6"/><path d="M20 4l-9 9"/><path d="M18 14v4a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h4"/></svg>',
    undo: '<svg viewBox="0 0 24 24"><path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/></svg>'
  };
  var MAX_NEW = 200; // must match editor.MaxNewRows
  var form = document.getElementById("editor");
  var rows = document.getElementById("rows");
  var herdadas = document.getElementById("herdadas"); // from other projects, read only
  var tpl = document.getElementById("new-row");
  var statusEl = document.getElementById("status");
  var save = document.getElementById("save");
  var dialog = document.getElementById("confirm");
  var dialogTitle = document.getElementById("confirm-title");
  var cancelBtn = document.getElementById("cancel");
  var exportForm = document.getElementById("exportar");
  var countEl = document.getElementById("count");
  var discard = document.getElementById("descartar");
  var discardTitle = document.getElementById("descartar-title");
  var discardText = document.getElementById("descartar-texto");
  var discardOk = document.getElementById("descartar-ok");
  var expira = document.getElementById("expira");
  var nextNew = 0;
  var pendingRemove = null;
  var pendingSubmit = null; // {form, submitter} waiting for "Descartar"
  var confirmed = false;    // the next submit was confirmed; let it go
  var expired = false;
  var leaving = false;      // a submit that leaves the page is on its way
  var total = 0;
  var novo = rows.hasAttribute("data-novo"); // a file that does not exist yet (doc 06 §60)
  var touched = false;      // the person wrote something in the new file

  // unsaved: there is something to lose. The names a new file starts with
  // are not the person's work.
  function unsaved() { return novo ? touched : total > 0; }

  function q(row, sel) { return row.querySelector(sel); }
  function keyInput(row) { return q(row, ".key input"); }
  function valInput(row) { return q(row, ".val input"); }

  function setIcons(row) {
    var eye = q(row, ".eye"), trash = q(row, ".trash"), undo = q(row, ".undo");
    ["gerar", "copiar", "origem"].forEach(function (n) {
      var b = q(row, "." + n);
      if (b) b.innerHTML = ICON[n];
    });
    if (eye) eye.innerHTML = ICON.eye;
    if (trash) trash.innerHTML = ICON.trash;
    if (undo) undo.innerHTML = ICON.undo;
  }

  function state(row) {
    var k = keyInput(row), v = valInput(row);
    if (row.dataset.kind === "new") {
      return (k.value.trim() === "" && v.value === "") ? "empty" : "new";
    }
    if (q(row, ".del").value === "1") return "removed";
    if (k.value.trim() !== k.defaultValue) return "renamed";
    if (v.value !== v.defaultValue) return "changed";
    return "same";
  }

  var LABEL = { changed: "alterada", renamed: "renomeada", "new": "nova", removed: "será removida" };

  // The counts are the difference between the names and values before and
  // after, as the summary after saving (editor.go, apply). A variable whose
  // line only got another name, new to the file, counts once, as renamed,
  // like the label of its line (achado 18 da QA).
  function refresh() {
    var before = {}, after = {}, vars = 0;
    var names = {}, problem = "", renames = {};
    var all = rows.querySelectorAll(".row");
    for (var i = 0; i < all.length; i++) {
      var row = all[i], s = state(row), k = keyInput(row);
      if (row.dataset.kind === "existing") before[k.defaultValue] = valInput(row).defaultValue;
      row.classList.toggle("changed", s === "changed" || s === "renamed");
      row.classList.toggle("removed", s === "removed");
      q(row, ".badge").textContent = LABEL[s] || "";
      k.classList.remove("invalid");
      if (s === "removed" || s === "empty") continue;
      vars++;
      var name = k.value.trim();
      after[name] = valInput(row).value;
      if (s === "renamed") renames[k.defaultValue] = name;
      if (name === "") {
        k.classList.add("invalid");
        problem = problem || "Toda variável precisa de um nome";
      } else if (!/^[A-Za-z_][A-Za-z0-9_.-]*$/.test(name)) {
        k.classList.add("invalid");
        problem = problem || "Nome inválido: " + name;
      } else if (names[name]) {
        k.classList.add("invalid");
        problem = problem || name + " aparece mais de uma vez";
      }
      names[name] = true;
    }
    var has = function (o, n) { return Object.prototype.hasOwnProperty.call(o, n); };
    var counts = { changed: 0, renamed: 0, "new": 0, removed: 0 }, n, moved = {};
    for (n in before) {
      if (has(renames, n) && !has(after, n) && renames[n] !== "" && !has(before, renames[n]) && !moved[renames[n]]) {
        counts.renamed++;
        moved[renames[n]] = true;
      } else if (!has(after, n)) counts.removed++;
      else if (after[n] !== before[n]) counts.changed++;
    }
    for (n in after) {
      if (n !== "" && !has(before, n) && !moved[n]) counts["new"]++;
    }
    // An inherited variable leaves the list while the file has one of the same
    // name: the file's value counts.
    if (herdadas) herdadas.querySelectorAll(".row").forEach(function (row) {
      row.hidden = has(names, row.getAttribute("data-nome"));
      if (!row.hidden) vars++;
    });
    if (countEl) countEl.textContent = novo && vars === 0 ? "nenhuma variável" : vars + (vars === 1 ? " variável" : " variáveis");
    total = counts.changed + counts.renamed + counts["new"] + counts.removed;
    var parts = [];
    if (counts.changed) parts.push(counts.changed + (counts.changed > 1 ? " alteradas" : " alterada"));
    if (counts.renamed) parts.push(counts.renamed + (counts.renamed > 1 ? " renomeadas" : " renomeada"));
    if (counts["new"]) parts.push(counts["new"] + (counts["new"] > 1 ? " novas" : " nova"));
    if (counts.removed) parts.push(counts.removed + (counts.removed > 1 ? " removidas" : " removida"));
    statusEl.classList.toggle("dirty", total > 0 && !problem);
    statusEl.classList.toggle("bad", !!problem);
    if (problem) statusEl.textContent = problem;
    else if (total === 0) statusEl.textContent = "Nenhuma alteração";
    else statusEl.textContent = total + (total > 1 ? " alterações · " : " alteração · ") + parts.join(" · ");
    save.disabled = total === 0 || !!problem || expired;
    if (novo && !problem) {
      var blank = 0;
      for (n in after) if (after[n] === "") blank++;
      statusEl.classList.remove("dirty");
      statusEl.textContent = blank ? blank + (blank > 1 ? " variáveis" : " variável") + " ainda sem valor" : "Nada foi gravado ainda";
    }
    save.textContent = novo ? "Criar arquivo" : total > 0 ? "Salvar " + total + (total > 1 ? " alterações" : " alteração") : "Salvar";
  }

  function toggleEye(btn) {
    var input = q(btn.parentNode, "input");
    var show = input.type === "password";
    input.type = show ? "text" : "password";
    btn.innerHTML = show ? ICON.eyeOff : ICON.eye;
    btn.classList.toggle("on", show);
    btn.title = show ? "Esconder valor" : "Mostrar valor";
    btn.setAttribute("aria-label", btn.title);
  }

  // Gerar valor (doc 06 §55): 32 letters and digits (190 bits) from the
  // browser's crypto. 248 is the largest multiple of 62 in a byte: the ones
  // above are thrown away, so that every character is equally likely.
  var LETRAS = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789";
  function strong() {
    var s = "", b = new Uint8Array(64);
    while (s.length < 32) {
      window.crypto.getRandomValues(b);
      for (var i = 0; i < b.length && s.length < 32; i++) {
        if (b[i] < 248) s += LETRAS.charAt(b[i] % 62);
      }
    }
    b.fill(0);
    return s;
  }

  // In an address (postgres://user:password@server/db) only the password
  // changes; null when the address has none, and nothing is touched.
  function withNew(value, novo) {
    if (value.indexOf("://") < 0) return novo;
    var m = /^(\s*[A-Za-z][A-Za-z0-9+.-]*:\/\/[^:@\/?#\s]*:)([^\/?#\s]+)(@[\s\S]*)$/.exec(value);
    return m ? m[1] + novo + m[3] : null;
  }

  function note(row, text, undo) {
    var line = q(row, ".gerado");
    if (!line) {
      line = document.createElement("div");
      line.className = "gerado";
      line.setAttribute("role", "status");
      row.appendChild(line);
    }
    line.textContent = text;
    if (!undo) return;
    var b = document.createElement("button");
    b.type = "button";
    b.className = "icon desgerar";
    b.innerHTML = ICON.undo;
    b.title = "Voltar ao valor de antes";
    b.setAttribute("aria-label", b.title);
    line.appendChild(b);
  }

  function generate(row) {
    var v = valInput(row), before = v.value;
    var novo = strong(), next = withNew(before, novo);
    if (next === null) {
      note(row, "Este endereço não tem senha para trocar. Nada mudou.");
      return;
    }
    if (row.egBefore === undefined) row.egBefore = before;
    row.egNew = novo;
    v.value = next;
    if (v.type === "password") toggleEye(q(row, ".eye"));
    q(row, ".copiar").hidden = !(navigator.clipboard && navigator.clipboard.writeText);
    note(row, "Se outro sistema usa este valor, troque lá também depois de salvar.", true);
    touched = true;
    refresh();
  }

  function ungenerate(row) {
    valInput(row).value = row.egBefore;
    forget(row);
    refresh();
  }

  // The person typed over it, or took it back: it is not the generated one.
  function forget(row) {
    var line = q(row, ".gerado"), copy = q(row, ".copiar");
    row.egBefore = row.egNew = undefined;
    if (line) line.remove();
    if (copy) copy.hidden = true;
  }

  // Copies only what was generated (the password, not the whole address), and
  // empties the clipboard after 30 s when the browser allows it (§33.3).
  var clearClip = null;
  function copy(row, btn) {
    navigator.clipboard.writeText(row.egNew).then(function () {
      btn.setAttribute("data-dica", "Copiado");
      clearTimeout(clearClip);
      clearClip = setTimeout(function () {
        navigator.clipboard.writeText("").catch(function () {});
        btn.setAttribute("data-dica", "Copiar");
      }, 30000);
    }, function () { btn.setAttribute("data-dica", "Não foi possível copiar"); });
  }

  function addRow() {
    if (nextNew >= MAX_NEW) return;
    var row = tpl.content.firstElementChild.cloneNode(true);
    q(row, ".nk").name = "nk" + nextNew;
    q(row, ".nv").name = "nv" + nextNew;
    nextNew++;
    setIcons(row);
    rows.appendChild(row);
    keyInput(row).focus();
    refresh();
  }

  rows.addEventListener("click", function (ev) {
    var btn = ev.target.closest("button");
    if (!btn) return;
    var row = btn.closest(".row");
    if (btn.classList.contains("eye")) {
      toggleEye(btn);
    } else if (btn.classList.contains("trash")) {
      if (row.dataset.kind === "new") { row.remove(); refresh(); return; }
      pendingRemove = row;
      dialogTitle.textContent = "Remover " + keyInput(row).defaultValue + "?";
      dialog.returnValue = "";
      dialog.showModal();
    } else if (btn.classList.contains("undo")) {
      q(row, ".del").value = "";
      refresh();
    } else if (btn.classList.contains("gerar")) {
      generate(row);
    } else if (btn.classList.contains("desgerar")) {
      ungenerate(row);
    } else if (btn.classList.contains("copiar")) {
      copy(row, btn);
    }
  });

  if (herdadas) herdadas.addEventListener("click", function (ev) {
    var btn = ev.target.closest("button");
    if (!btn) return;
    if (btn.classList.contains("eye")) toggleEye(btn); // Editar em…: webui, 72-editar-origem.js
  });

  // Ask before leaving with changes not saved (Cancelar, Baixar…).
  function askDiscard(form, submitter, title, text, ok) {
    pendingSubmit = { form: form, submitter: submitter };
    discardTitle.textContent = title;
    discardText.textContent = text;
    discardOk.textContent = ok;
    discard.returnValue = "";
    discard.showModal();
  }

  discard.addEventListener("close", function () {
    var p = pendingSubmit;
    pendingSubmit = null;
    if (discard.returnValue !== "ok" || !p) return;
    confirmed = true;
    if (p.form.requestSubmit) p.form.requestSubmit(p.submitter);
    else p.submitter.click();
  });

  // Click outside the box closes the modal, like Esc (doc 06 §27.5).
  function closeOnOutsideClick(d) {
    d.addEventListener("click", function (ev) {
      if (ev.target !== d) return;
      var r = d.getBoundingClientRect();
      if (ev.clientX < r.left || ev.clientX > r.right || ev.clientY < r.top || ev.clientY > r.bottom) d.close("cancel");
    });
  }
  closeOnOutsideClick(dialog);
  closeOnOutsideClick(discard);

  dialog.addEventListener("close", function () {
    if (dialog.returnValue === "ok" && pendingRemove) {
      q(pendingRemove, ".del").value = "1";
      var v = valInput(pendingRemove);
      if (v.type === "text") toggleEye(q(pendingRemove, ".eye"));
      refresh();
    }
    pendingRemove = null;
  });

  rows.addEventListener("input", function (ev) {
    var row = ev.target.closest(".row");
    touched = true;
    if (row && ev.target === valInput(row)) forget(row);
    refresh();
  });
  document.getElementById("add").addEventListener("click", addRow);
  function guardSubmit(ev, title, text, ok) {
    if (expired) { ev.preventDefault(); showExpired(); return; }
    if (confirmed) { confirmed = false; leaving = true; return; }
    if (!unsaved()) return;
    ev.preventDefault();
    askDiscard(ev.target, ev.submitter, title, text, ok);
  }

  form.addEventListener("submit", function (ev) {
    if (expired) { ev.preventDefault(); showExpired(); return; }
    // Enter in a field: the form's first button (hidden, disabled) keeps it
    // from submitting; only Salvar and Cancelar send the form.
    if (!ev.submitter || ev.submitter.classList.contains("padrao")) { ev.preventDefault(); return; }
    if (ev.submitter === save) {
      if (save.disabled) ev.preventDefault();
      else leaving = true;
      return;
    }
    if (ev.submitter === cancelBtn) {
      if (novo) guardSubmit(ev, "Descartar o arquivo?", "Ele ainda não foi criado, e o que você escreveu vai se perder.", "Descartar");
      else guardSubmit(ev, "Descartar as alterações?",
        "As alterações que você fez ainda não foram salvas e vão se perder.", "Descartar");
    }
  });

  if (exportForm) {
    exportForm.addEventListener("submit", function (ev) {
      guardSubmit(ev, "Baixar sem salvar?",
        "O arquivo baixado tem os valores salvos. Pedir o download recarrega o editor, e as alterações que você ainda não salvou vão se perder.",
        "Descartar e baixar");
    });
  }

  // Reload, Back or closing the window with changes not saved: the browser
  // asks first, like Cancelar (achado 23 da QA). Salvar, and Cancelar or
  // Baixar already confirmed, leave without asking.
  window.addEventListener("beforeunload", function (ev) {
    if (leaving || expired || !unsaved()) return;
    ev.preventDefault();
    ev.returnValue = "";
  });

  // The editor closes by itself after a while (Session.Timeout): warn two
  // minutes before; after that, say nothing was saved and lead back.
  function clock(d) {
    var h = d.getHours(), m = d.getMinutes();
    return (h < 10 ? "0" : "") + h + ":" + (m < 10 ? "0" : "") + m;
  }

  function showExpired() {
    expired = true;
    save.disabled = true;
    expira.className = "err-msg";
    expira.textContent = novo ? "O tempo acabou e nada foi criado." : "A edição fechou por tempo e nada foi salvo.";
    var volta = expira.getAttribute("data-volta");
    if (volta) {
      var a = document.createElement("a");
      a.href = volta;
      a.textContent = "Voltar à home";
      expira.appendChild(a);
    } else {
      expira.appendChild(document.createTextNode(" Pode fechar esta janela e abrir o editor de novo."));
    }
    expira.hidden = false;
    expira.scrollIntoView({ block: "nearest" });
  }

  // Mais 10 minutos (doc 06 §29.8): the button of the webui package asks
  // the server for more time and tells the answer in an "eg-prazo" event;
  // here the warning and the end are scheduled again. After the last one,
  // the warning says it is the final deadline.
  var more = document.getElementById("mais-tempo");
  var expiraTexto = document.getElementById("expira-texto");
  var moreLeft = more ? parseInt(more.getAttribute("data-restantes"), 10) || 0 : 0;
  var warnTimer = null, endTimer = null;
  var WARN = 120;
  function schedule(left) {
    clearTimeout(warnTimer);
    clearTimeout(endTimer);
    if (!(left > 0)) return;
    var end = new Date(Date.now() + left * 1000);
    warnTimer = setTimeout(function () {
      if (expired) return;
      expira.className = "warnbox prazo";
      expiraTexto.textContent = "A edição fecha às " + clock(end) + ". " +
        (moreLeft > 0 ? "Salve antes disso, ou as alterações se perdem." : "Este é o prazo final; salve antes.");
      expira.hidden = false;
      if (more) more.hidden = moreLeft <= 0;
    }, Math.max(left - WARN, 0) * 1000);
    endTimer = setTimeout(function () {
      if (more) more.hidden = true;
      showExpired();
    }, left * 1000);
  }
  if (more) {
    more.addEventListener("eg-prazo", function (ev) {
      var d = ev.detail || {};
      if (d.segundos > 0) {
        moreLeft = d.restantes;
        more.hidden = true;
        expira.hidden = true;
        schedule(d.segundos);
        return;
      }
      moreLeft = 0;
      more.hidden = true;
      expiraTexto.textContent = d.mensagem;
      expira.hidden = false;
    });
  }
  schedule(parseInt(expira.getAttribute("data-segundos"), 10));

  var existing = rows.querySelectorAll(".row");
  for (var i = 0; i < existing.length; i++) setIcons(existing[i]);
  if (herdadas) herdadas.querySelectorAll(".row").forEach(setIcons);
  if (novo) {
    // The names of another environment, without values; or one empty line.
    rows.querySelectorAll(".nome-inicial").forEach(function (h) {
      addRow();
      keyInput(rows.lastElementChild).value = h.value;
      h.remove();
    });
    if (!rows.querySelector(".row")) addRow();
    var first = rows.querySelector(".row");
    (keyInput(first).value ? valInput(first) : keyInput(first)).focus();
  }
  refresh();
})();
