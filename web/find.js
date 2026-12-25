// Search rendered source lines, including text split by grep's <mark> nodes.
// Only the current occurrence needs a DOM Range.
function occurrence(code, start, end) {
  const walker = document.createTreeWalker(code, NodeFilter.SHOW_TEXT);
  const range = new Range();
  let offset = 0;
  while (walker.nextNode()) {
    const node = walker.currentNode;
    const next = offset + node.length;
    if (offset <= start && start < next) range.setStart(node, start - offset);
    if (end <= next) {
      range.setEnd(node, end - offset);
      return range;
    }
    offset = next;
  }
}

export function pageSearch(view) {
  const bar = document.getElementById("findBar");
  const input = document.getElementById("findText");
  const count = document.getElementById("findCount");
  const prev = document.getElementById("findPrev");
  const next = document.getElementById("findNext");
  let lines = [],
    total = 0,
    index = -1,
    current;
  function show(scroll) {
    CSS.highlights?.delete("page-match");
    current?.code.classList.remove("page-match");
    current = null;
    prev.disabled = next.disabled = !total;
    count.textContent = !input.value
      ? ""
      : total
        ? `${index + 1}/${total}`
        : "0 件";
    if (index < 0) return;
    const line = lines.findLast((l) => l.base <= index);
    const { code, offsets } = line;
    const start = offsets[index - line.base];
    current = { code, start };
    const range = occurrence(code, start, start + input.value.length);
    if (CSS.highlights && globalThis.Highlight)
      CSS.highlights.set("page-match", new Highlight(range));
    else code.classList.add("page-match");
    if (!scroll) return;
    const rect = range.getBoundingClientRect();
    const box = view.getBoundingClientRect();
    const zoom = view.currentCSSZoom || 1;
    if (rect.top < box.top + 44 * zoom || rect.bottom > box.bottom)
      view.scrollTop += (rect.top - box.top - box.height / 2) / zoom;
    if (rect.left < box.left || rect.right > box.right)
      view.scrollLeft += (rect.left - box.left - box.width / 2) / zoom;
  }

  function refresh(scroll = false) {
    if (bar.hidden) return;
    lines = [];
    total = 0;
    index = -1;
    if (input.value) {
      const pattern = new RegExp(
        input.value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"),
        "giu",
      );
      for (const code of view.querySelectorAll("section:not(.folded) code")) {
        const text = code.textContent;
        const offsets = [];
        let match;
        while ((match = pattern.exec(text))) offsets.push(match.index);
        if (!offsets.length) continue;
        if (!scroll && current?.code === code) {
          const i = offsets.indexOf(current.start);
          if (i >= 0) index = total + i;
        }
        lines.push({ code, offsets, base: total });
        total += offsets.length;
      }
    }
    if (index < 0 && total) index = 0;
    show(scroll);
  }

  function move(delta) {
    if (!total) return;
    index = (index + delta + total) % total;
    show(true);
  }
  function close() {
    if (bar.hidden) return false;
    bar.hidden = true;
    lines = [];
    total = 0;
    index = -1;
    show(false);
    view.focus({ preventScroll: true });
    return true;
  }
  document.getElementById("findClose").onclick = close;
  prev.onclick = () => move(-1);
  next.onclick = () => move(1);
  input.oninput = (e) => {
    if (!e.isComposing) refresh(true);
  };
  input.oncompositionend = () => refresh(true);
  bar.onkeydown = (e) => {
    if (e.isComposing || e.keyCode === 229) return;
    if (e.target !== input || e.key !== "Enter") return;
    move(e.shiftKey ? -1 : 1);
    e.preventDefault();
    e.stopPropagation();
  };
  return {
    open() {
      if (bar.hidden) {
        bar.hidden = false;
        refresh(true);
      }
      input.focus();
      input.select();
    },
    refresh,
    close,
  };
}
