import { post } from "./api.js";

function nextRequest(query, result) {
  if (!result.Next && !result.Resume) return null;
  return {
    ...query,
    Offset: result.Next,
    Resume: result.Resume,
    Generation: result.Generation,
    Refresh: false,
  };
}

// A new query must start at the beginning: old offsets depend on the filter,
// ordering, and snapshot. Build one result before replacing the current DOM.
export async function loadPages(
  query,
  depth,
  signal,
  targetHits = 0,
  reuse = new Map(),
) {
  function restore(page) {
    page.Docs = page.Docs.map((d) => {
      if (!d.Reuse) return d;
      const saved = reuse.get(d.Path);
      if (!saved) throw Error("再読み込みの対象が変わりました");
      page.Hits += saved.Hits;
      return saved.Change === d.Change ? saved : { ...saved, Change: d.Change };
    });
    return page;
  }
  let result = restore(await post("/view", query, signal));
  let next = nextRequest(query, result);
  const documents = result.Docs;
  const warnings = result.Warnings || [];
  let checked = result.Checked;
  let pages = 1;
  let hits = result.Hits;
  // More context can push a previously loaded hit beyond the last page.
  // Bound extra work even if the user requests a million context lines.
  while (
    next &&
    !(
      next.Resume &&
      reuse.get(next.Resume.Path)?.Partial &&
      query.Reload &&
      !query.Reload.Paths.includes(next.Resume.Path)
    ) &&
    (pages < depth || (hits < targetHits && pages < depth + 4))
  ) {
    const page = restore(await post("/view", next, signal));
    if (next.Resume) {
      const previous = documents.at(-1);
      const part = page.Docs.shift();
      if (
        !part ||
        previous?.Path !== part.Path ||
        previous.Version !== part.Version
      )
        throw Error("続行中に原文が変わりました。再読み込みしてください");
      previous.Hits += part.Hits;
      Object.assign(previous.Marks, part.Marks);
      for (const chunk of part.Chunks || []) previous.Chunks.push(chunk);
    }
    for (const d of page.Docs) documents.push(d);
    for (const message of page.Warnings || []) warnings.push(message);
    checked += page.Checked;
    hits += page.Hits;
    result = page;
    next = nextRequest(query, page);
    pages++;
  }
  return {
    result: {
      ...result,
      Docs: documents,
      Hits: hits,
      Warnings: warnings,
      Checked: checked,
    },
    next,
    pages,
  };
}
