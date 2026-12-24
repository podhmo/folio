export const node = (name, text, cls) => {
  const el = document.createElement(name);
  if (text != null) el.textContent = text;
  if (cls) el.className = cls;
  return el;
};
export function button(text, click, cls) {
  const el = node("button", text, cls);
  el.onclick = click;
  return el;
}
function rows(d, { Start: start, End: end, Lines }) {
  const frag = document.createDocumentFragment();
  for (let i = start; i < end; i++) {
    const row = node("div", null, "line");
    row.dataset.line = i + 1;
    const code = node("code");
    if (d.Marks[i])
      d.Marks[i].forEach((s, j) => code.append(j % 2 ? node("mark", s) : s));
    else code.textContent = Lines[i - start];
    row.append(code);
    frag.append(row);
  }
  return frag;
}

export function sectionFor(d, i, rel, deferLayout, read, report) {
  const section = node("section");
  section.dataset.index = i;
  section.append(node("h2", rel));
  section.querySelector("h2").title = d.Path;
  appendChunks(section, d, 0, read, report);
  // Keep all source nodes searchable. Estimate offscreen height before wrapping.
  if (deferLayout) {
    const count = d.Chunks.reduce((n, r) => n + r.End - r.Start, 0);
    const gaps = section.childElementCount - count - 1;
    section.style.containIntrinsicHeight =
      "auto " + (45 + count * 22.4 + gaps * 30) + "px";
    section.style.contentVisibility = "auto";
  }
  return section;
}

export function appendChunks(section, d, start, read, report) {
  function gap(parent, start, end) {
    if (end <= start) return;
    const count = Math.min(2000, end - start);
    const el = button(
      "＋　" +
        (end - start) +
        " 行省略" +
        (count < end - start ? "（先頭 " + count + " 行を展開）" : ""),
      async () => {
        el.disabled = true;
        try {
          const chunk = await read(d, start, start + count);
          if (!el.isConnected) return;
          const fragment = rows(d, chunk);
          gap(fragment, chunk.End, end);
          el.replaceWith(fragment);
        } catch (error) {
          if (el.isConnected) report(error.message);
          el.disabled = false;
        }
      },
      "gap",
    );
    parent.append(el);
  }

  const title = section.querySelector("h2");
  title.querySelector("span")?.remove();
  title.prepend(
    node(
      "span",
      d.Count +
        " 行" +
        (d.Hits ? "　" + d.Hits + " 件" : "") +
        (d.Partial ? "　続きあり" : ""),
    ),
  );
  let last = start;
  for (const chunk of d.Chunks || []) {
    gap(section, last, chunk.Start);
    section.append(rows(d, chunk));
    last = chunk.End;
  }
  if (!d.Partial) gap(section, last, d.Count);
}
