// Match offsets and DOM text nodes both use UTF-16. Walk each line once,
// even when grep split it into many text nodes and <mark> elements.
function* occurrences(code, offsets, length) {
  const walker = document.createTreeWalker(code, NodeFilter.SHOW_TEXT);
  let node = walker.nextNode(),
    base = 0;
  for (const start of offsets) {
    while (base + node.length <= start) {
      base += node.length;
      node = walker.nextNode();
    }
    const startContainer = node,
      startOffset = start - base;
    const end = start + length;
    while (base + node.length < end) {
      base += node.length;
      node = walker.nextNode();
    }
    yield {
      startContainer,
      startOffset,
      endContainer: node,
      endOffset: end - base,
    };
  }
}

const canHighlight =
  CSS.highlights && globalThis.Highlight && globalThis.StaticRange;

function highlightMatches(view, lines, total, length) {
  if (!canHighlight) {
    for (const { code } of lines) code.classList.add("page-matches");
    return () => {
      for (const { code } of lines) code.classList.remove("page-matches");
    };
  }
  const matches = new Highlight();
  CSS.highlights.set("page-matches", matches);
  function add({ code, offsets }) {
    const ranges = [];
    for (const point of occurrences(code, offsets, length)) {
      const range = new StaticRange(point);
      matches.add(range);
      ranges.push(range);
    }
    return ranges;
  }
  if (total <= 4096) {
    for (const line of lines) add(line);
    return () => CSS.highlights.delete("page-matches");
  }

  // Keep every hit navigable without retaining a range for every offscreen hit.
  const byCode = new Map(lines.map((line) => [line.code, line]));
  const observer = new IntersectionObserver(
    (entries) => {
      if (CSS.highlights.get("page-matches") !== matches) return;
      for (const { target, isIntersecting } of entries) {
        const line = byCode.get(target);
        if (isIntersecting && !line.ranges) line.ranges = add(line);
        if (!isIntersecting && line.ranges) {
          for (const range of line.ranges) matches.delete(range);
          line.ranges = null;
        }
      }
    },
    { root: view, rootMargin: "400px 0px" },
  );
  for (const { code } of lines) observer.observe(code);
  return () => {
    observer.disconnect();
    CSS.highlights.delete("page-matches");
  };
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
    current,
    clearMatches;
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
    const [point] = occurrences(code, [start], input.value.length);
    const range = new Range();
    range.setStart(point.startContainer, point.startOffset);
    range.setEnd(point.endContainer, point.endOffset);
    if (canHighlight) {
      const active = new Highlight(range);
      active.priority = 1;
      CSS.highlights.set("page-match", active);
    } else code.classList.add("page-match");
    if (!scroll) return;
    const rect = range.getBoundingClientRect();
    const box = view.getBoundingClientRect();
    const zoom = view.currentCSSZoom || 1;
    if (rect.top < box.top + 44 * zoom || rect.bottom > box.bottom)
      view.scrollTop += (rect.top - box.top - box.height / 2) / zoom;
    if (rect.left < box.left || rect.right > box.right)
      view.scrollLeft += (rect.left - box.left - box.width / 2) / zoom;
  }

  function reset() {
    clearMatches?.();
    clearMatches = null;
    lines = [];
    total = 0;
    index = -1;
  }
  function refresh(scroll = false) {
    if (bar.hidden) return;
    reset();
    if (input.value) {
      const pattern = new RegExp(
        input.value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"),
        "giu",
      );
      for (const code of view.querySelectorAll(
        "section:not(.folded) .line > code",
      )) {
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
    if (total) {
      clearMatches = highlightMatches(view, lines, total, input.value.length);
      if (index < 0) index = 0;
    }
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
    reset();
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
