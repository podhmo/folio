const $ = (id) => document.getElementById(id);

export function liveUpdates(documents, reload, refresh, report) {
  const dialog = $("reloadDialog");
  const list = $("reloadList");
  $("reload").onclick = () => {
    const { docs, current } = documents();
    if (!docs.length) return;
    list.replaceChildren(
      ...docs.map((doc, i) => {
        const label = document.createElement("label");
        const box = document.createElement("input");
        box.type = "checkbox";
        box.value = doc.Path;
        box.checked = i === current;
        label.append(box, " " + doc.Path);
        return label;
      }),
    );
    $("reloadAll").checked = docs.length === 1;
    $("applyReload").disabled = false;
    dialog.showModal();
    list.querySelector(":checked")?.scrollIntoView({ block: "nearest" });
  };
  $("reloadAll").onchange = () => {
    for (const box of list.querySelectorAll("input"))
      box.checked = $("reloadAll").checked;
    list.onchange();
  };
  list.onchange = () => {
    $("reloadAll").checked = !list.querySelector("input:not(:checked)");
    $("applyReload").disabled = !list.querySelector(":checked");
  };
  $("cancelReload").onclick = () => dialog.close();
  $("reloadForm").onsubmit = (event) => {
    event.preventDefault();
    const paths = Array.from(
      list.querySelectorAll(":checked"),
      (box) => box.value,
    );
    dialog.close();
    reload(paths);
  };

  let scope, push, active, key;
  function connect(force = false) {
    if (!scope) return;
    const watch = $("watch").value;
    const body = JSON.stringify({ ...scope, Watch: watch });
    if (!force && key === body) return;
    active?.abort();
    key = body;
    $("watch").removeAttribute("data-ready");
    if (!watch && !push) return;
    active = new AbortController();
    listen(body, active.signal, false);
  }
  async function listen(body, signal, reconnecting) {
    try {
      const res = await fetch("/events", {
        method: "POST",
        headers: { "X-Folio": "1", "Content-Type": "application/json" },
        body,
        signal,
      });
      if (!res.ok) {
        const message = await res.text();
        if (signal.aborted) return;
        report(message);
        if ($("watch").value) {
          $("watch").value = "";
          connect();
        }
        return;
      }
      const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
      let buffer = "";
      while (!signal.aborted) {
        const { value, done } = await reader.read();
        if (done) break;
        buffer += value;
        const lines = buffer.split("\n");
        buffer = lines.pop();
        for (const line of lines) {
          if (signal.aborted) return;
          const msg = JSON.parse(line);
          if (msg.error) {
            report(msg.error);
            $("watch").value = "";
            connect();
            return;
          }
          if (msg.ready) {
            $("watch").dataset.ready = "true";
            if (reconnecting) refresh();
          } else reload(msg.paths);
        }
      }
    } catch (err) {
      if (!signal.aborted) report("更新通知を再接続します");
    }
    if (signal.aborted) return;
    $("watch").removeAttribute("data-ready");
    setTimeout(() => {
      if (!signal.aborted) listen(body, signal, true);
    }, 1000);
  }
  $("watch").onchange = () => connect();
  window.addEventListener("pagehide", () => active?.abort());
  window.addEventListener("pageshow", (e) => {
    if (e.persisted) {
      connect(true);
      refresh();
    }
  });
  return (query, enabled, force) => {
    push = enabled;
    scope = {
      Exploration: query.Exploration,
      Cwd: query.Cwd,
      Filter: query.Filter,
    };
    connect(force);
  };
}
