// DOM Range and String.slice both use UTF-16 offsets, including inside marks.
function offset(code, container, index, fallback) {
  if (!code.contains(container)) return fallback;
  const part = document.createRange();
  part.selectNodeContents(code);
  part.setEnd(container, index);
  return part.toString().length;
}
export function groups(view, docs, all = false) {
  const selection = getSelection();
  const range =
    !all && !selection.isCollapsed && selection.rangeCount
      ? selection.getRangeAt(0)
      : null;
  const chunks = [];
  if (!all && (!range || !view.contains(range.commonAncestorContainer)))
    return chunks;
  for (const code of view.querySelectorAll(
    "section:not(.folded) .line > code",
  )) {
    if (range && !range.intersectsNode(code)) continue;
    const row = code.parentNode;
    const d = docs[row.closest("section").dataset.index],
      n = +row.dataset.line;
    let s = code.textContent;
    if (range) {
      const a = offset(code, range.startContainer, range.startOffset, 0);
      const b = offset(code, range.endContainer, range.endOffset, s.length);
      s = s.slice(a, b);
    }
    let last = chunks.at(-1);
    if (!last || last.path !== d.Path || last.end + 1 !== n) {
      last = { path: d.Path, start: n, lines: [] };
      chunks.push(last);
    }
    last.end = n;
    last.lines.push(s);
  }
  return chunks;
}
export function format(chunks, mode) {
  return chunks
    .map(({ path, start, end, lines }) => {
      const pos = path + ":" + start + (start === end ? "" : "-" + end);
      if (mode === "pos") return pos;
      const text = lines.join("\n");
      if (mode === "raw") return text;
      let length = 3;
      for (const match of text.matchAll(/`+/g))
        length = Math.max(length, match[0].length + 1);
      const fence = "`".repeat(length);
      const lang =
        path
          .split(".")
          .pop()
          .match(/^[a-z0-9]+$/i)?.[0] || "";
      return "### " + pos + "\n\n" + fence + lang + "\n" + text + "\n" + fence;
    })
    .join(mode === "raw" ? "\n\n…\n\n" : mode === "pos" ? "\n" : "\n\n");
}
