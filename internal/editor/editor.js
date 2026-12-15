(function () {
  "use strict";
  var ICON = {
    eye: '<svg viewBox="0 0 24 24"><path d="M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0"/><circle cx="12" cy="12" r="3"/></svg>',
    eyeOff: '<svg viewBox="0 0 24 24"><path d="M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.747 10.747 0 0 1-1.444 2.49"/><path d="M14.084 14.158a3 3 0 0 1-4.242-4.242"/><path d="M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143"/><path d="m2 2 20 20"/></svg>',
    trash: '<svg viewBox="0 0 24 24"><path d="M3 6h18"/><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"/><path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/><path d="M10 11v6"/><path d="M14 11v6"/></svg>',
    undo: '<svg viewBox="0 0 24 24"><path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/></svg>'
  };
  var MAX_NEW = 200; // must match editor.MaxNewRows
  var form = document.getElementById("editor");
  var rows = document.getElementById("rows");
  var tpl = document.getElementById("new-row");
  var statusEl = document.getElementById("status");
  var save = document.getElementById("save");
  var dialog = document.getElementById("confirm");
  var dialogTitle = document.getElementById("confirm-title");
  var nextNew = 0;
  var pendingRemove = null;

  function q(row, sel) { return row.querySelector(sel); }
  function keyInput(row) { return q(row, ".key input"); }
  function valInput(row) { return q(row, ".val input"); }

  function setIcons(row) {
    var eye = q(row, ".eye"), trash = q(row, ".trash"), undo = q(row, ".undo");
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
    if (k.value !== k.defaultValue || v.value !== v.defaultValue) return "changed";
    return "same";
  }

  var LABEL = { changed: "alterada", "new": "nova", removed: "será removida" };

  function refresh() {
    var counts = { changed: 0, "new": 0, removed: 0 };
    var names = {}, problem = "";
    var all = rows.querySelectorAll(".row");
    for (var i = 0; i < all.length; i++) {
      var row = all[i], s = state(row), k = keyInput(row);
      row.classList.toggle("changed", s === "changed");
      row.classList.toggle("removed", s === "removed");
      q(row, ".badge").textContent = LABEL[s] || "";
      if (counts[s] !== undefined) counts[s]++;
      k.classList.remove("invalid");
      if (s === "removed" || s === "empty") continue;
      var name = k.value.trim();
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
    var total = counts.changed + counts["new"] + counts.removed;
    var parts = [];
    if (counts.changed) parts.push(counts.changed + (counts.changed > 1 ? " alteradas" : " alterada"));
    if (counts["new"]) parts.push(counts["new"] + (counts["new"] > 1 ? " novas" : " nova"));
    if (counts.removed) parts.push(counts.removed + (counts.removed > 1 ? " removidas" : " removida"));
    statusEl.classList.toggle("dirty", total > 0 && !problem);
    statusEl.classList.toggle("bad", !!problem);
    if (problem) statusEl.textContent = problem;
    else if (total === 0) statusEl.textContent = "Nenhuma alteração";
    else statusEl.textContent = total + (total > 1 ? " alterações · " : " alteração · ") + parts.join(" · ");
    save.disabled = total === 0 || !!problem;
    save.textContent = total > 0 ? "Salvar " + total + (total > 1 ? " alterações" : " alteração") : "Salvar";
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
    }
  });

  dialog.addEventListener("close", function () {
    if (dialog.returnValue === "ok" && pendingRemove) {
      q(pendingRemove, ".del").value = "1";
      var v = valInput(pendingRemove);
      if (v.type === "text") toggleEye(q(pendingRemove, ".eye"));
      refresh();
    }
    pendingRemove = null;
  });

  rows.addEventListener("input", refresh);
  document.getElementById("add").addEventListener("click", addRow);
  form.addEventListener("submit", function (ev) {
    if (ev.submitter && ev.submitter.id === "save" && save.disabled) ev.preventDefault();
  });

  var existing = rows.querySelectorAll(".row");
  for (var i = 0; i < existing.length; i++) setIcons(existing[i]);
  refresh();
})();
