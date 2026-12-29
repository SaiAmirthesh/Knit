package webpeer

const mobileHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<title>Knit</title>
<style>
  :root {
    --bg: #070807; --surface: #0c0e0c; --surface2: #111411;
    --line: #232723; --ink: #f5f7f5; --muted: #9da49d;
    --signal: #23f670; --danger: #fb7185;
  }
  * { box-sizing: border-box; margin: 0; padding: 0; }
  html, body { background: var(--bg); color: var(--ink); font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Arial, sans-serif; min-height: 100%; }
  body { display: flex; flex-direction: column; min-height: 100dvh; }
  .strip { background: var(--signal); color: #041407; font: 700 10px/1.4 ui-monospace, Menlo, monospace; letter-spacing: .08em; text-transform: uppercase; text-align: center; padding: 6px 12px; }
  header { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 14px 16px; border-bottom: 1px solid var(--line); }
  .brand { display: inline-flex; align-items: center; gap: 8px; font-size: 19px; font-weight: 700; letter-spacing: -0.02em; }
  .brand svg { width: 22px; height: 22px; }
  .pill { font: 600 10px/1 ui-monospace, Menlo, monospace; text-transform: uppercase; letter-spacing: .06em; padding: 6px 8px; border: 1px solid var(--line); color: var(--muted); display: inline-flex; align-items: center; gap: 6px; }
  .dot { width: 6px; height: 6px; background: var(--muted); display: inline-block; }
  .dot.on { background: var(--signal); }
  main { flex: 1; width: 100%; max-width: 640px; margin: 0 auto; padding: 16px; display: flex; flex-direction: column; gap: 14px; }
  .card { background: var(--surface); border: 1px solid var(--line); padding: 18px; }
  .eyebrow { font: 11px/1.4 ui-monospace, Menlo, monospace; letter-spacing: .07em; text-transform: uppercase; color: var(--signal); margin-bottom: 8px; }
  h1 { font-size: 22px; font-weight: 600; text-transform: uppercase; letter-spacing: -0.01em; margin-bottom: 8px; }
  p.sub { color: var(--muted); font-size: 13px; line-height: 1.5; }
  label { display: block; font-size: 11px; text-transform: uppercase; letter-spacing: .06em; color: var(--muted); margin-top: 14px; }
  input[type=text], input[type=password] {
    width: 100%; margin-top: 6px; background: var(--surface2); border: 1px solid #2f342f;
    color: var(--ink); padding: 12px; font-size: 16px; font-family: ui-monospace, Menlo, monospace; outline: none; border-radius: 0;
  }
  input:focus { border-color: var(--signal); }
  button, .btn {
    display: inline-flex; align-items: center; justify-content: center; gap: 6px;
    border: 0; padding: 12px 16px; font: 700 12px/1 ui-monospace, Menlo, monospace;
    letter-spacing: .06em; text-transform: uppercase; cursor: pointer; text-decoration: none; border-radius: 0;
  }
  .btn-primary { background: var(--signal); color: #041407; width: 100%; }
  .btn-white { background: #fff; color: #000; }
  .btn-ghost { background: transparent; color: var(--muted); border: 1px solid #353b35; }
  .btn-danger { background: rgba(251,113,133,.12); color: #fecdd3; border: 1px solid rgba(251,113,133,.4); }
  button:disabled { opacity: .45; cursor: not-allowed; }
  .alert { padding: 10px 12px; font-size: 13px; border: 1px solid rgba(251,113,133,.45); background: rgba(251,113,133,.12); color: #fecdd3; margin-top: 12px; }
  .ok { border-color: rgba(35,246,112,.4); background: rgba(35,246,112,.1); color: #d4ff98; }
  .hidden { display: none !important; }
  .drop { border: 1px dashed #353b35; background: #0a0c0a; padding: 20px; text-align: center; }
  .bar-wrap { height: 6px; background: #000; margin-top: 12px; overflow: hidden; }
  .bar { height: 100%; background: var(--signal); width: 0%; transition: width .12s; }
  .msgs { max-height: 280px; overflow-y: auto; display: flex; flex-direction: column; gap: 8px; margin-bottom: 12px; }
  .msg { max-width: 85%; padding: 9px 12px; font-size: 14px; line-height: 1.4; border: 1px solid var(--line); background: #141714; word-break: break-word; white-space: pre-wrap; }
  .msg.out { align-self: flex-end; border-color: rgba(35,246,112,.4); background: rgba(35,246,112,.12); }
  .msg small { display: block; text-align: right; color: var(--muted); font: 10px/1.2 ui-monospace, Menlo, monospace; margin-top: 4px; }
  .row { display: flex; gap: 8px; }
  .row input { margin-top: 0; flex: 1; font-family: inherit; font-size: 15px; }
  .files { list-style: none; display: flex; flex-direction: column; gap: 10px; margin-top: 10px; }
  .file-item { border: 1px solid var(--line); background: #080a08; padding: 12px; }
  .file-head { display: flex; justify-content: space-between; gap: 8px; align-items: center; font-size: 13px; }
  .file-name { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .file-meta { font: 11px/1 ui-monospace, Menlo, monospace; color: var(--muted); flex-shrink: 0; }
  .file-item img { margin-top: 8px; width: 100%; max-height: 240px; object-fit: cover; border: 1px solid var(--line); display: block; }
  .file-actions { margin-top: 8px; display: flex; gap: 8px; }
  .empty { color: #6f776f; font-size: 12px; text-align: center; padding: 10px 0; }
</style>
</head>
<body>
<div class="strip">Local Wi-Fi / Hotspot / 2 Devices Max</div>
<header>
  <span class="brand">
    <svg viewBox="0 0 30 30" aria-hidden="true"><path fill="#f5f7f5" d="M0 0h9v9H0zM0 21h9v9H0z"/><path fill="#23f670" d="M0 10.5h19.5v9H0zM21 0h9v9h-9zM21 21h9v9h-9z"/></svg>
    Knit
  </span>
  <div style="display:flex;gap:8px;align-items:center">
    <span class="pill"><span id="dot" class="dot"></span><span id="statusText">Not paired</span></span>
    <button id="disconnectBtn" class="btn-danger hidden" style="padding:7px 10px;font-size:10px" type="button">Disconnect</button>
  </div>
</header>

<main>
  <section id="pairView" class="card">
    <div class="eyebrow">[ Pair with laptop ]</div>
    <h1>Enter 7-char code</h1>
    <p class="sub">Enter the one-time code shown on your laptop to connect directly over your local Wi-Fi or hotspot.</p>
    <form id="pairForm">
      <label>7-character code
        <input id="codeInput" type="text" maxlength="7" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder="aB3!x9Q" required>
      </label>
      <label>Device name (optional)
        <input id="nameInput" type="text" maxlength="40" placeholder="My Phone">
      </label>
      <button id="pairBtn" class="btn-primary" style="margin-top:16px" type="submit">Connect</button>
      <div id="pairErr" class="alert hidden"></div>
    </form>
  </section>

  <section id="appView" class="hidden" style="display:flex;flex-direction:column;gap:14px">
    <div id="globalErr" class="alert hidden"></div>

    <div class="card">
      <div class="eyebrow">[ Send files &amp; photos ]</div>
      <div class="drop">
        <p style="font-size:14px;font-weight:600">Share directly to laptop Downloads/Knit</p>
        <p class="sub" style="margin-top:4px">Pick one or more files, photos, or videos.</p>
        <input id="fileInput" type="file" multiple class="hidden">
        <button id="pickBtn" class="btn-white" style="margin-top:14px" type="button">Choose File / Photo</button>
        <div id="uploadWrap" class="hidden">
          <p id="uploadLabel" class="sub" style="margin-top:10px;font-family:ui-monospace,Menlo,monospace;font-size:11px"></p>
          <div class="bar-wrap"><div id="uploadBar" class="bar"></div></div>
        </div>
      </div>
    </div>

    <div class="card">
      <div class="eyebrow">[ Quick text ]</div>
      <div id="msgs" class="msgs"><p class="empty">No messages yet.</p></div>
      <form id="textForm" class="row">
        <input id="textInput" type="text" placeholder="Type a note or paste a link..." autocomplete="off">
        <button id="sendTextBtn" class="btn-primary" style="width:auto;padding:12px 16px" type="submit">Send</button>
      </form>
    </div>

    <div class="card">
      <div class="eyebrow">[ Files (<span id="fileCount">0</span>) ]</div>
      <ul id="files" class="files"><li class="empty">Finished transfers appear here.</li></ul>
    </div>
  </section>
</main>

<script>
(() => {
  let token = "";
  let es = null;
  const messages = [];
  const files = [];

  const $ = (id) => document.getElementById(id);
  const pairView = $("pairView");
  const appView = $("appView");
  const dot = $("dot");
  const statusText = $("statusText");
  const disconnectBtn = $("disconnectBtn");
  const pairErr = $("pairErr");
  const globalErr = $("globalErr");
  const codeInput = $("codeInput");
  const nameInput = $("nameInput");

  function fmtBytes(n) {
    if (!n || n <= 0) return "0 B";
    const u = ["B", "KiB", "MiB", "GiB"];
    const i = Math.min(Math.floor(Math.log(n) / Math.log(1024)), u.length - 1);
    const v = n / Math.pow(1024, i);
    return (v >= 100 || i === 0 ? v.toFixed(0) : v.toFixed(1)) + " " + u[i];
  }
  function fmtTime(iso) {
    const d = new Date(iso);
    return isNaN(d.getTime()) ? "" : d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  }
  function showErr(el, msg) {
    if (!msg) { el.classList.add("hidden"); el.textContent = ""; return; }
    el.textContent = msg;
    el.classList.remove("hidden");
  }
  function authHeaders(extra) {
    return Object.assign(token ? { "X-Knit-Token": token } : {}, extra || {});
  }

  function renderMessages() {
    const wrap = $("msgs");
    if (!messages.length) {
      wrap.innerHTML = '<p class="empty">No messages yet.</p>';
      return;
    }
    wrap.innerHTML = "";
    for (const m of messages) {
      const div = document.createElement("div");
      div.className = "msg " + (m.direction === "out" ? "out" : "in");
      div.textContent = m.body;
      const small = document.createElement("small");
      small.textContent = fmtTime(m.timestamp);
      div.appendChild(small);
      wrap.appendChild(div);
    }
    wrap.scrollTop = wrap.scrollHeight;
  }

  function renderFiles() {
    $("fileCount").textContent = String(files.length);
    const ul = $("files");
    if (!files.length) {
      ul.innerHTML = '<li class="empty">Finished transfers appear here.</li>';
      return;
    }
    ul.innerHTML = "";
    for (const f of files) {
      const li = document.createElement("li");
      li.className = "file-item";
      const head = document.createElement("div");
      head.className = "file-head";
      const nm = document.createElement("span");
      nm.className = "file-name";
      nm.textContent = f.file_name;
      const meta = document.createElement("span");
      meta.className = "file-meta";
      meta.textContent = (f.direction === "out" ? "Sent" : "From laptop") + " · " + fmtBytes(f.total_size);
      head.append(nm, meta);
      li.appendChild(head);

      if (f.download_url) {
        const q = token ? "?token=" + encodeURIComponent(token) : "";
        if (f.kind === "image") {
          const img = document.createElement("img");
          img.src = f.download_url + (q ? q + "&inline=1" : "?inline=1");
          img.alt = f.file_name;
          li.appendChild(img);
        }
        const actions = document.createElement("div");
        actions.className = "file-actions";
        const a = document.createElement("a");
        a.className = "btn btn-white";
        a.href = f.download_url + q;
        a.download = f.file_name;
        a.textContent = "Save / Download";
        actions.appendChild(a);
        li.appendChild(actions);
      }
      ul.appendChild(li);
    }
  }

  function setConnected(hostName) {
    pairView.classList.add("hidden");
    appView.classList.remove("hidden");
    disconnectBtn.classList.remove("hidden");
    dot.classList.add("on");
    statusText.textContent = hostName || "Connected";
    showErr(pairErr, "");
    showErr(globalErr, "");
    if (history.replaceState && location.hash) history.replaceState(null, "", "/");

    if (es) es.close();
    es = new EventSource("/m/events" + (token ? "?token=" + encodeURIComponent(token) : ""));
    es.addEventListener("snapshot", (ev) => {
      const s = JSON.parse(ev.data);
      messages.length = 0;
      for (const m of (s.messages || [])) messages.push(m);
      files.length = 0;
      for (const f of (s.files || [])) files.push(f);
      renderMessages();
      renderFiles();
    });
    es.addEventListener("text", (ev) => {
      messages.push(JSON.parse(ev.data));
      renderMessages();
    });
    es.addEventListener("file", (ev) => {
      files.unshift(JSON.parse(ev.data));
      renderFiles();
    });
    es.addEventListener("unpaired", () => {
      resetUI("Session closed by laptop.");
    });
  }

  function resetUI(msg) {
    if (es) { es.close(); es = null; }
    token = "";
    messages.length = 0;
    files.length = 0;
    appView.classList.add("hidden");
    disconnectBtn.classList.add("hidden");
    pairView.classList.remove("hidden");
    dot.classList.remove("on");
    statusText.textContent = "Not paired";
    if (msg) showErr(pairErr, msg);
  }

  async function doPair(code) {
    showErr(pairErr, "");
    $("pairBtn").disabled = true;
    try {
      const res = await fetch("/m/pair", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ code: code.trim(), name: nameInput.value.trim() || "Phone" }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || ("Failed (" + res.status + ")"));
      token = data.token || "";
      setConnected(data.host_name);
    } catch (err) {
      showErr(pairErr, err.message || "Could not connect.");
    } finally {
      $("pairBtn").disabled = false;
    }
  }

  $("pairForm").addEventListener("submit", (e) => {
    e.preventDefault();
    doPair(codeInput.value);
  });

  disconnectBtn.addEventListener("click", async () => {
    await fetch("/m/disconnect", { method: "POST", headers: authHeaders() }).catch(() => {});
    resetUI("");
  });

  $("textForm").addEventListener("submit", async (e) => {
    e.preventDefault();
    const body = $("textInput").value.trim();
    if (!body) return;
    showErr(globalErr, "");
    $("sendTextBtn").disabled = true;
    try {
      const res = await fetch("/m/text", {
        method: "POST",
        headers: authHeaders({ "Content-Type": "application/json" }),
        body: JSON.stringify({ body }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || "Send failed");
      $("textInput").value = "";
      messages.push({ id: data.msg_id, direction: "out", body, timestamp: new Date().toISOString() });
      renderMessages();
    } catch (err) {
      showErr(globalErr, err.message);
    } finally {
      $("sendTextBtn").disabled = false;
    }
  });

  $("pickBtn").addEventListener("click", () => $("fileInput").click());
  $("fileInput").addEventListener("change", async (e) => {
    const list = Array.from(e.target.files || []);
    e.target.value = "";
    for (const file of list) {
      await uploadOne(file);
    }
  });

  function uploadOne(file) {
    return new Promise((resolve) => {
      showErr(globalErr, "");
      $("uploadWrap").classList.remove("hidden");
      $("uploadLabel").textContent = "Uploading " + file.name + " (0%)";
      $("uploadBar").style.width = "0%";

      const xhr = new XMLHttpRequest();
      xhr.open("POST", "/m/upload");
      if (token) xhr.setRequestHeader("X-Knit-Token", token);
      xhr.upload.onprogress = (ev) => {
        if (ev.lengthComputable) {
          const pct = Math.min(100, Math.round((ev.loaded / ev.total) * 100));
          $("uploadLabel").textContent = "Uploading " + file.name + " (" + pct + "%)";
          $("uploadBar").style.width = pct + "%";
        }
      };
      xhr.onload = () => {
        let data = {};
        try { data = JSON.parse(xhr.responseText || "{}"); } catch {}
        if (xhr.status >= 200 && xhr.status < 300) {
          $("uploadLabel").textContent = "Sent " + file.name + " ✓";
          $("uploadBar").style.width = "100%";
          files.unshift({
            transfer_id: data.transfer_id,
            direction: "out",
            file_name: data.file_name || file.name,
            kind: data.kind || "file",
            total_size: data.total_size || file.size,
            timestamp: new Date().toISOString(),
          });
          renderFiles();
        } else {
          showErr(globalErr, data.error || ("Upload failed (" + xhr.status + ")"));
        }
        resolve();
      };
      xhr.onerror = () => {
        showErr(globalErr, "Network error while uploading " + file.name);
        resolve();
      };
      const form = new FormData();
      form.append("file", file, file.name);
      xhr.send(form);
    });
  }

  // Auto-fill and connect when opened from QR code (/join#<code>).
  if (location.hash && location.hash.length > 1) {
    const rawHash = location.hash.slice(1);
    let hashCode = rawHash;
    try { hashCode = decodeURIComponent(rawHash); } catch {}
    hashCode = hashCode.trim();
    if (hashCode.length === 7) {
      codeInput.value = hashCode;
      doPair(hashCode);
    }
  }
})();
</script>
</body>
</html>
`
