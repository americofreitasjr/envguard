// Buscar: em Projetos, filtra a lista enquanto a pessoa digita (doc 06
// §31.1). Abre os cartões que batem, esconde os outros e as linhas que não
// batem, atualiza a contagem "N de M" e guarda ?q= no endereço. Compara só
// nomes que a página já mostra (projeto, pasta, arquivo, tag e variáveis),
// nunca valores. Sem script, a busca continua com Enter, no servidor.
// O Editar leva a busca digitada, para a home voltar com ela.
EG.comportamento("buscar", function (campo) {
  "use strict";
  var grupos = Array.prototype.slice.call(document.querySelectorAll("details.grp[data-busca]"));
  var contagem = document.querySelector("[data-eg-mostrados]");
  var vazio = document.querySelector("[data-eg-vazio]");
  var antes = grupos.map(function (g) { return g.open; });
  var vazioAntes = vazio ? vazio.hidden : true;
  function bate(el, q) {
    return (el.getAttribute("data-busca") || "").toLowerCase().indexOf(q) >= 0;
  }
  function filtrar() {
    var q = campo.value.trim().toLowerCase();
    var arquivos = {}, cartoes = 0;
    grupos.forEach(function (g, i) {
      var doCartao = q !== "" && bate(g, q), alguma = false;
      g.querySelectorAll("tr[data-busca]").forEach(function (tr) {
        var ok = q === "" || doCartao || bate(tr, q);
        tr.hidden = !ok;
        if (ok) {
          alguma = true;
          arquivos[tr.getAttribute("data-arquivo")] = true;
        }
      });
      var mostra = q === "" || doCartao || alguma;
      g.hidden = !mostra;
      g.open = q === "" ? antes[i] : mostra;
      if (mostra) { cartoes++; }
    });
    if (contagem) { contagem.textContent = String(Object.keys(arquivos).length); }
    if (vazio) { vazio.hidden = q === "" ? vazioAntes : cartoes > 0; }
    // Editar leva a busca de volta à página (doc 06 §31.3).
    document.querySelectorAll("form input[type=hidden][name=q]").forEach(function (oculto) {
      oculto.value = campo.value.trim();
    });
    var u = new URL(location.href);
    if (q === "") { u.searchParams.delete("q"); } else { u.searchParams.set("q", campo.value.trim()); }
    history.replaceState(null, "", u.pathname + u.search + u.hash);
  }
  campo.addEventListener("input", filtrar);
});
