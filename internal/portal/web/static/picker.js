// Pickers: choosing from a list too long to show. Each .picker on a page
// already works without this file, through its Search button and a page
// that is shown again. This makes it live: matches arrive while you type,
// in a pane that scrolls, and what you tick moves up among what is chosen.
// What is chosen is sent with the form as ordinary tick boxes either way.
(function () {
  "use strict";
  document.querySelectorAll(".picker").forEach(function (box) {
    var kind = box.dataset.kind, name = box.dataset.name, total = box.dataset.total;
    var text = box.querySelector(".picker-search input[type=text]");
    var shown = box.querySelector("input[name='found_" + name + "']");
    var chosen = box.querySelector(".picker-chosen");
    var found = box.querySelector(".picker-found");
    var count = box.querySelector(".picker-count");
    var said = box.querySelector(".picker-said");
    var more = box.querySelector(".picker-more");
    if (!kind || !text || !chosen || !found || !count || !said || !more) {
      return;
    }
    var next = "", asked = 0, timer = 0;

    function isChosen(id) {
      return Array.prototype.some.call(chosen.querySelectorAll("input[type=checkbox]"), function (c) { return c.value === id; });
    }
    function say() {
      count.textContent = chosen.querySelectorAll("input[type=checkbox]").length + " chosen of " + total;
    }
    function row(item) {
      var label = document.createElement("label"), tick = document.createElement("input");
      tick.type = "checkbox";
      tick.name = name;
      tick.value = item.id;
      label.appendChild(tick);
      label.appendChild(document.createTextNode(" " + item.label));
      if (item.note) {
        var note = document.createElement("span");
        note.className = "meta";
        note.textContent = " " + item.note;
        label.appendChild(note);
      }
      return label;
    }
    function load(fresh) {
      var mine = ++asked;
      var address = "/pick/" + kind + "?q=" + encodeURIComponent(text.value) + (fresh || !next ? "" : "&after=" + encodeURIComponent(next));
      fetch(address, { credentials: "same-origin", headers: { "Accept": "application/json" } }).then(function (r) {
        if (!r.ok) { throw new Error(String(r.status)); }
        return r.json();
      }).then(function (answer) {
        if (mine !== asked) { return; }
        if (fresh) { found.textContent = ""; }
        answer.items.forEach(function (item) {
          if (!isChosen(item.id)) { found.appendChild(row(item)); }
        });
        next = answer.next;
        more.hidden = !next;
        // The matches are for this text now, so sending the form is not a search.
        if (shown) { shown.value = text.value.trim(); }
        said.textContent = answer.total === 0 ? "Nothing matches." : answer.total + (answer.total === 1 ? " matches" : " match") + (text.value.trim() ? "." : " in all.");
      }).catch(function () {
        // Without an answer the picker goes back to its Search button, which needs none.
        if (mine !== asked) { return; }
        box.classList.remove("live");
        said.textContent = "The list could not be fetched just now. The Search button still works.";
      });
    }

    box.classList.add("live");
    text.addEventListener("input", function () {
      clearTimeout(timer);
      timer = setTimeout(function () { load(true); }, 200);
    });
    text.addEventListener("keydown", function (e) {
      if (e.key === "Enter") {
        e.preventDefault();
        clearTimeout(timer);
        load(true);
      }
    });
    more.addEventListener("click", function () { load(false); });
    box.addEventListener("change", function (e) {
      var tick = e.target;
      if (!tick || tick.type !== "checkbox" || tick.name !== name) { return; }
      var label = tick.closest("label");
      if (tick.checked && label.parentNode === found) {
        chosen.appendChild(label);
      } else if (!tick.checked && label.parentNode === chosen) {
        label.remove();
        load(true);
      }
      say();
    });
    say();
  });
})();
