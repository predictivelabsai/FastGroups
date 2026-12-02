// FastGroups client: composer uploads, live messages over SSE, mobile pane switching.
(function () {
  "use strict";
  const $ = (s, el) => (el || document).querySelector(s);

  function app() { return $("#app"); }
  function chat() { return $("#chat"); }
  function currentGroup() { const c = chat(); return c && c.dataset.group ? c.dataset.group : ""; }

  // Stick to the bottom while media above loads, unless the reader scrolled up.
  let stick = true;
  function scrollBottom(force) {
    const m = $("#messages");
    if (!m) return;
    const near = m.scrollHeight - m.scrollTop - m.clientHeight < 240;
    if (force || near) { m.scrollTop = m.scrollHeight; stick = true; }
  }
  function wireMessages() {
    const m = $("#messages");
    if (!m || m.dataset.wired) return;
    m.dataset.wired = "1";
    stick = true;
    m.addEventListener("scroll", () => { stick = m.scrollHeight - m.scrollTop - m.clientHeight < 80; }, { passive: true });
    const onLoad = (e) => { if (stick && /^(IMG|VIDEO)$/.test(e.target.tagName)) m.scrollTop = m.scrollHeight; };
    m.addEventListener("load", onLoad, true);
    m.addEventListener("loadedmetadata", onLoad, true);
  }

  function toast(msg) {
    const t = document.createElement("div");
    t.className = "toast"; t.textContent = msg; t.setAttribute("role", "status");
    document.body.appendChild(t);
    setTimeout(() => t.remove(), 3500);
  }

  function insertMessage(html, id) {
    const m = $("#messages");
    if (!m || document.getElementById("m" + id)) return false;
    m.insertAdjacentHTML("beforeend", html);
    htmx.process(m.lastElementChild);
    return true;
  }

  let refreshTimer;
  function refreshList() {
    clearTimeout(refreshTimer);
    refreshTimer = setTimeout(() => {
      const q = ($(".search input") || {}).value || "";
      htmx.ajax("GET", "/partials/groups?active=" + encodeURIComponent(currentGroup()) + "&q=" + encodeURIComponent(q), { target: "#group-list", swap: "innerHTML" });
    }, 150);
  }

  function setActive() {
    const g = currentGroup();
    const a = app();
    if (!a) return;
    a.classList.toggle("show-chat", !!g);
    const hid = $("#active-id"); if (hid) hid.value = g;
    document.querySelectorAll(".group-item").forEach((el) => el.classList.toggle("active", el.dataset.group === g));
    const c = chat();
    document.title = c && c.dataset.title ? c.dataset.title + " · FastGroups" : "FastGroups";
    if (g) { const b = $("[data-group='" + g + "'] .badge"); if (b) b.remove(); }
  }

  // ---- composer ----
  function wireComposer() {
    const form = $("#composer");
    if (!form || form.dataset.wired) return;
    form.dataset.wired = "1";
    const ta = $("#body-input", form), fileInput = $("#file-input", form), preview = $("#attach-preview", form);
    const bar = $(".upload-bar", form), barFill = bar ? bar.firstElementChild : null, send = $(".send", form);

    const grow = () => { ta.style.height = "auto"; ta.style.height = Math.min(ta.scrollHeight, 140) + "px"; };
    ta.addEventListener("input", grow);
    ta.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); form.requestSubmit(); }
    });
    fileInput.addEventListener("change", () => {
      const f = fileInput.files[0];
      preview.innerHTML = "";
      if (!f) { preview.hidden = true; return; }
      if (f.size > 50 * 1024 * 1024) { toast("Fail on liiga suur (max 50 MB)."); fileInput.value = ""; preview.hidden = true; return; }
      const url = URL.createObjectURL(f);
      const el = document.createElement(f.type.startsWith("video/") ? "video" : "img");
      el.src = url; if (el.tagName === "VIDEO") { el.muted = true; }
      const name = document.createElement("span"); name.className = "ap-name"; name.textContent = f.name;
      const x = document.createElement("button"); x.type = "button"; x.className = "icon-btn"; x.setAttribute("aria-label", "Eemalda"); x.textContent = "✕";
      x.onclick = () => { fileInput.value = ""; preview.hidden = true; preview.innerHTML = ""; };
      preview.append(el, name, x); preview.hidden = false;
      ta.placeholder = "Lisa allkiri (valikuline)"; ta.focus();
    });
    form.addEventListener("submit", (e) => {
      e.preventDefault();
      if (!ta.value.trim() && !fileInput.files.length) return;
      const fd = new FormData(form);
      const xhr = new XMLHttpRequest();
      xhr.open("POST", form.action);
      xhr.setRequestHeader("Accept", "application/json");
      send.disabled = true;
      if (fileInput.files.length && bar) { bar.hidden = false; barFill.style.width = "0"; }
      xhr.upload.onprogress = (ev) => { if (ev.lengthComputable && barFill) barFill.style.width = (100 * ev.loaded / ev.total) + "%"; };
      xhr.onload = () => {
        send.disabled = false; if (bar) bar.hidden = true;
        let data = {};
        try { data = JSON.parse(xhr.responseText); } catch (_) {}
        if (xhr.status >= 200 && xhr.status < 300 && data.html) {
          insertMessage(data.html, data.id);
          ta.value = ""; grow(); fileInput.value = ""; preview.hidden = true; preview.innerHTML = "";
          ta.placeholder = "Kirjuta sõnum";
          scrollBottom(true); refreshList();
        } else {
          toast(data.error || "Saatmine ebaõnnestus (" + xhr.status + ").");
        }
      };
      xhr.onerror = () => { send.disabled = false; if (bar) bar.hidden = true; toast("Võrguviga. Proovi uuesti."); };
      xhr.send(fd);
    });
  }

  // ---- live updates ----
  let es;
  function connect() {
    if (!app() || typeof EventSource === "undefined") return;
    es = new EventSource("/events");
    es.addEventListener("msg", (ev) => {
      let d; try { d = JSON.parse(ev.data); } catch (_) { return; }
      if (String(d.group_id) === currentGroup()) {
        if (insertMessage(d.html, d.id)) {
          scrollBottom(d.mine);
          fetch("/g/" + d.group_id + "/read", { method: "POST" });
        }
      }
      refreshList();
    });
  }

  // ---- drawer, modal, lightbox, back ----
  document.addEventListener("click", (e) => {
    const t = e.target;
    if (t.closest("[data-close-drawer]")) { $("#drawer").innerHTML = ""; }
    if (t.closest("[data-close-modal]") && (t.closest("button") || t.classList.contains("modal-backdrop"))) { $("#modal").innerHTML = ""; }
    const lb = t.closest("[data-lightbox]");
    if (lb) {
      e.preventDefault();
      const box = $("#lightbox");
      box.innerHTML = ""; const img = document.createElement("img"); img.src = lb.dataset.lightbox; img.alt = "";
      box.appendChild(img); box.hidden = false;
    } else if (t.closest("#lightbox")) { $("#lightbox").hidden = true; }
    const back = t.closest("[data-back]");
    if (back && window.matchMedia("(max-width: 767px)").matches) {
      e.preventDefault();
      app().classList.remove("show-chat");
      history.pushState({}, "", "/");
    }
  });
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape") { $("#drawer") && ($("#drawer").innerHTML = ""); $("#modal") && ($("#modal").innerHTML = ""); const lb = $("#lightbox"); if (lb) lb.hidden = true; }
  });

  document.addEventListener("htmx:afterSwap", (e) => {
    if (e.detail.target && e.detail.target.id === "chat" || (e.detail.elt && e.detail.elt.id === "chat")) {
      $("#drawer").innerHTML = "";
      setActive(); wireComposer(); wireMessages(); scrollBottom(true);
    }
  });
  document.addEventListener("htmx:afterSettle", () => { setActive(); wireComposer(); wireMessages(); });
  window.addEventListener("popstate", () => { window.location.reload(); });

  document.addEventListener("DOMContentLoaded", () => {
    setActive(); wireComposer(); wireMessages(); scrollBottom(true); connect();
  });
})();
