// Anchor the top of the reader to source coordinates, independent of the
// explicitly selected editor target. Offsets are relative to the scroll pane.
export function capture(view, docs) {
  const box = view.getBoundingClientRect();
  const target = document
    .elementFromPoint(box.left + 20, box.top + 50)
    ?.closest(".line,.gap");
  if (!target || !view.contains(target)) return null;
  const section = target.closest("section");
  return {
    path: docs[section.dataset.index].Path,
    line: target.dataset.line
      ? Number(target.dataset.line)
      : Number(target.dataset.start) + 1,
    top: target.getBoundingClientRect().top - box.top,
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
  const y = Math.max(anchor.top, 40 - rect.height);
  view.scrollTop += rect.top - view.getBoundingClientRect().top - y;
  view.scrollLeft = anchor.left;
  return true;
}
