// Only explicit gap clicks enter this tab-local store. Neither server pages nor
// matching lines are pinned. A different revision invalidates the old entries.
export class Expansions {
  #recent = [];
  #units = 0;
  #lines = 0;

  get size() {
    return this.#recent.length;
  }

  #remove(i) {
    const [entry] = this.#recent.splice(i, 1);
    this.#units -= entry.units;
    this.#lines -= entry.chunk.Lines.length;
  }

  clear() {
    this.#recent = [];
    this.#units = this.#lines = 0;
  }

  remember(doc, chunk) {
    const units = chunk.Lines.reduce((n, s) => n + s.length, 0);
    this.#recent.push({ path: doc.Path, version: doc.Version, chunk, units });
    this.#units += units;
    this.#lines += chunk.Lines.length;
    while (
      this.#units > 4 * 1024 * 1024 ||
      this.#lines > 30000 ||
      this.size > 256
    )
      this.#remove(0);
  }

  forDocument(doc) {
    const chunks = [];
    for (let i = this.size - 1; i >= 0; i--) {
      const entry = this.#recent[i];
      if (entry.path !== doc.Path) continue;
      if (entry.version !== doc.Version) this.#remove(i);
      else chunks.push(entry.chunk);
    }
    return chunks.sort((a, b) => a.Start - b.Start);
  }
}

// Clip saved text to a *current* gap: hits and context from the new search
// always take precedence, even if a hit splits an old expansion in two.
export function* insideGap(chunks, start, end) {
  for (const chunk of chunks) {
    if (chunk.Start >= end) break;
    const a = Math.max(start, chunk.Start),
      b = Math.min(end, chunk.End);
    if (a >= b) continue;
    yield {
      Start: a,
      End: b,
      Lines: chunk.Lines.slice(a - chunk.Start, b - chunk.Start),
    };
    start = b;
  }
}
