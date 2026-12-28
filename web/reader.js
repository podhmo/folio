import { insideGap } from "./expansions.js";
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
function rows(
  d,
  chunk,
  start = chunk.Start,
  end = chunk.End,
  frag = document.createDocumentFragment(),
) {
  for (let i = start; i < end; i++) {
    const row = node("div", null, "line");
    row.dataset.line = i + 1;
    const code = node("code");
    if (d.Marks[i])
      d.Marks[i].forEach((s, j) => code.append(j % 2 ? node("mark", s) : s));
    else code.textContent = chunk.Lines[i - chunk.Start];
    row.append(code);
    frag.append(row);
  }
  return frag;
}

// Build long contiguous runs offscreen, directly in their final blocks.
// Keep the current result interactive until the whole response is ready.
export async function prepareRuns(docs, reused, signal) {
  const runs = new Map();
  let slice = performance.now();
  for (const d of docs) {
    if (reused.get(d.Path) === d) continue;
    for (const chunk of d.Chunks || []) {
      if (chunk.End - chunk.Start < 2048) continue;
      const fragment = document.createDocumentFragment();
      for (let start = chunk.Start; start < chunk.End; start += 128) {
        const end = Math.min(start + 128, chunk.End);
        const block = rows(d, chunk, start, end, node("div"));
        block.style.containIntrinsicHeight =
          "auto " + (end - start) * 22.4 + "px";
        block.classList.add("deferred");
        fragment.append(block);
        if (performance.now() - slice >= 8) {
          if (globalThis.scheduler?.yield) await globalThis.scheduler.yield();
          else await new Promise((resolve) => setTimeout(resolve, 0));
          signal.throwIfAborted();
          slice = performance.now();
        }
      }
      runs.set(chunk, fragment);
    }
  }
  return runs;
}

// Group large files as well as deferring offscreen files. Keep all lines in
// the DOM for browser search, range selection and source-accurate copying.
function blocks(fragment) {
  if (fragment.childElementCount <= 256) return fragment;
  const result = document.createDocumentFragment();
  while (fragment.firstChild) {
    const block = node("div");
    let height = 0;
    while (fragment.firstChild && block.childElementCount < 128) {
      const item = fragment.firstChild;
      height += item.classList.contains("gap") ? 30 : 22.4;
      block.append(item);
    }
    block.style.containIntrinsicHeight = "auto " + height + "px";
    block.classList.add("deferred");
    result.append(block);
  }
  return result;
}

export function fileSize(bytes) {
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let i = 0;
  while (bytes >= 1024 && i < units.length - 1) {
    bytes /= 1024;
    i++;
  }
  return Number(bytes.toFixed(1)) + " " + units[i];
}

export function sectionFor(d, i, rel, deferLayout, gapsUI) {
  const section = node("section");
  section.dataset.index = i;
  const heading = node("h2", rel);
  heading.title = d.Path;
  if (!d.BinaryBytes || d.Preview)
    heading.prepend(node("button", null, "fold"));
  section.append(heading);
  if (d.HTML) {
    section.classList.add("markdown");
    heading.prepend(
      node(
        "span",
        (d.Change ? d.Change + "　" : "") + d.Count + " 行　HTML",
      ),
    );
    const content = node("div", null, "rendered-markdown");
    content.innerHTML = d.HTML;
    section.append(content);
    if (deferLayout) {
      section.style.containIntrinsicHeight =
        "auto " + (45 + Math.max(8, d.Count) * 22.4) + "px";
      section.classList.add("deferred");
    }
    return section;
  }
  if (d.BinaryBytes) {
    section.className = "binary";
    const size = node(
      "span",
      (d.Change ? d.Change + "　" : "") + fileSize(d.BinaryBytes),
    );
    size.title = d.BinaryBytes.toLocaleString() + " B";
    section.firstChild.prepend(size);
    return section;
  }
  const { gaps, restored } = appendChunks(section, d, 0, gapsUI);
  // Keep all source nodes searchable. Estimate offscreen height before wrapping.
  if (deferLayout) {
    const count = d.Chunks.reduce((n, r) => n + r.End - r.Start, 0);
    section.style.containIntrinsicHeight =
      "auto " + (45 + (count + restored) * 22.4 + gaps * 30) + "px";
    section.classList.add("deferred");
  }
  return section;
}

export function appendChunks(
  section,
  d,
  start,
  { saved, remember, read, report, runs, onExpand },
) {
  const expanded = saved.forDocument(d);
  let gaps = 0,
    restored = 0;
  function gap(parent, start, end) {
    if (end <= start) return;
    for (const piece of insideGap(expanded, start, end)) {
      buttonForGap(parent, start, piece.Start);
      parent.append(rows(d, piece));
      restored += piece.End - piece.Start;
      start = piece.End;
    }
    buttonForGap(parent, start, end);
  }
  function buttonForGap(parent, start, end) {
    if (end <= start) return;
    gaps++;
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
          remember(d, chunk);
          const fragment = rows(d, chunk);
          buttonForGap(fragment, chunk.End, end);
          el.replaceWith(blocks(fragment));
          onExpand();
        } catch (error) {
          if (el.isConnected) report(error.message);
          el.disabled = false;
        }
      },
      "gap",
    );
    el.dataset.start = start;
    el.dataset.end = end;
    parent.append(el);
  }

  const title = section.querySelector("h2");
  title.querySelector("span")?.remove();
  title.prepend(
    node(
      "span",
      (d.Change ? d.Change + "　" : "") +
        d.Count +
        " 行" +
        (d.Hits ? "　" + d.Hits + " 件" : "") +
        (d.Partial ? "　続きあり" : ""),
    ),
  );
  const fragment = document.createDocumentFragment();
  let last = start;

  for (const chunk of d.Chunks || []) {
    gap(fragment, last, chunk.Start);
    if (runs.has(chunk)) {
      section.append(blocks(fragment), runs.get(chunk));
    } else fragment.append(rows(d, chunk));
    last = chunk.End;
  }
  if (!d.Partial) gap(fragment, last, d.Count);
  section.append(blocks(fragment));
  return { gaps, restored };
}
