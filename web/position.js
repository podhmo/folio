// Anchor the top of the reader to source coordinates, independent of the
// explicitly selected editor target. Offsets are relative to the scroll pane.
export function capture(view, docs) {
  const box = view.getBoundingClientRect();
  const scale = view.currentCSSZoom || 1;
  const target = document
    .elementFromPoint(Math.max(0, box.left) + 20 * scale, box.top + 50 * scale)
    ?.closest(".line,.gap");
  if (!target || !view.contains(target)) return null;
  const section = target.closest("section");
  return {
    path: docs[section.dataset.index].Path,
    line: target.dataset.line
      ? Number(target.dataset.line)
      : Number(target.dataset.start) + 1,
    top: (target.getBoundingClientRect().top - box.top) / scale,
    left: view.scrollLeft,
  };
}

export function restore(view, docs, sections, anchor) {
  if (!anchor) return false;
  const i = docs.findIndex((d) => d.Path === anchor.path);
  if (i < 0) return false;
  const section = sections[i];
  let target = section.querySelector('[data-line="' + anchor.line + '"]');
  if (!target) {
    for (const gap of section.querySelectorAll(".gap")) {
      if (
        Number(gap.dataset.start) < anchor.line &&
        anchor.line <= Number(gap.dataset.end)
      ) {
        target = gap;
        break;
      }
    }
  }
  if (!target) return false;
  const rect = target.getBoundingClientRect();
  const scale = view.currentCSSZoom || 1;
  const y = Math.max(anchor.top, 52 - rect.height / scale);
  view.scrollTop += (rect.top - view.getBoundingClientRect().top) / scale - y;
  view.scrollLeft = anchor.left;
  return true;
}

// A match is local to one version of one file. Reordering the document list
// must not turn "next match" into "first match".
export function captureMatch(mark, docs) {
  if (!mark) return null;
  const row = mark.closest(".line");
  const doc = docs[row.closest("section").dataset.index];
  return {
    path: doc.Path,
    version: doc.Version,
    line: row.dataset.line,
    ordinal: [...row.querySelectorAll("mark")].indexOf(mark),
  };
}
export function findMatch(saved, docs, sections, marks) {
  if (!saved) return -1;
  const i = docs.findIndex(
    (d) => d.Path === saved.path && d.Version === saved.version,
  );
  if (i < 0) return -1;
  const row = sections[i].querySelector('[data-line="' + saved.line + '"]');
  const mark = row?.querySelectorAll("mark")[saved.ordinal];
  return mark ? marks.indexOf(mark) : -1;
}
