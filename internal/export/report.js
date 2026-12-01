// Light interactivity of the nvn HTML report: sortable tables, a text
// filter per table and the identical-rows toggle. No network, no server.
(function () {
  "use strict";
  function shown(table) {
    var out = document.querySelector('.shown[data-for="' + table.id + '"]');
    if (!out) return;
    var rows = table.tBodies[0].rows, n = 0;
    var hideIdentical = table.classList.contains("hide-identical");
    for (var i = 0; i < rows.length; i++) {
      var r = rows[i];
      if (!r.classList.contains("filtered") && !(hideIdentical && r.classList.contains("identical"))) n++;
    }
    out.textContent = n + " of " + rows.length + " rows shown";
  }
  document.querySelectorAll("table").forEach(function (table) {
    var heads = table.tHead.rows[0].cells;
    Array.prototype.forEach.call(heads, function (th, col) {
      function sort() {
        var asc = th.getAttribute("aria-sort") !== "ascending";
        Array.prototype.forEach.call(heads, function (h) { h.setAttribute("aria-sort", "none"); });
        th.setAttribute("aria-sort", asc ? "ascending" : "descending");
        var num = th.dataset.num === "1";
        var body = table.tBodies[0];
        var rows = Array.prototype.slice.call(body.rows);
        rows.sort(function (a, b) {
          var x = a.cells[col], y = b.cells[col];
          var u = x.dataset.v !== undefined ? x.dataset.v : x.textContent;
          var v = y.dataset.v !== undefined ? y.dataset.v : y.textContent;
          var c = num ? (parseFloat(u) || 0) - (parseFloat(v) || 0) : u.localeCompare(v, undefined, { numeric: true });
          return asc ? c : -c;
        });
        rows.forEach(function (r) { body.appendChild(r); });
      }
      th.addEventListener("click", sort);
      th.addEventListener("keydown", function (e) { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); sort(); } });
    });
    shown(table);
  });
  document.querySelectorAll("input.filter").forEach(function (input) {
    var table = document.getElementById(input.dataset.table);
    input.addEventListener("input", function () {
      var words = input.value.toLowerCase().split(/\s+/).filter(Boolean);
      Array.prototype.forEach.call(table.tBodies[0].rows, function (row) {
        var t = row.textContent.toLowerCase();
        row.classList.toggle("filtered", !words.every(function (w) { return t.indexOf(w) >= 0; }));
      });
      shown(table);
    });
  });
  document.querySelectorAll("input[data-toggle]").forEach(function (box) {
    var table = document.getElementById(box.dataset.table);
    box.addEventListener("change", function () {
      table.classList.toggle("hide-" + box.dataset.toggle, !box.checked);
      shown(table);
    });
  });
})();
