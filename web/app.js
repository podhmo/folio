import { pageSearch } from "./find.js";
import { liveUpdates } from "./live.js";
import { previews } from "./previews.js";
import { capture, restore, captureMatch, findMatch } from "./position.js";
import { Expansions } from "./expansions.js";
import { loadPages } from "./pages.js";
import { post } from "./api.js";
import { groups, format } from "./selection.js";
import {
  prepareRuns,
  appendChunks,
  button,
  fileSize,
  node,
  sectionFor,
} from "./reader.js";
const $ = (id) => document.getElementById(id);
const view = $("view"),
  list = $("list");
const find = pageSearch(view);
function pressed(id) {
  return $(id).ariaPressed === "true";
}
let cwd = "",
  docs = [],
  sections = [],
  marks = [],
  current = 0,
  line = 1;
let selected,
  activeHit = -1,
  timer,
  controller,
  generation = 0,
  toastTimer;
function toast(text) {
  const el = document.querySelector("output");
  el.textContent = text;
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (el.hidden = true), 2400);
}
function show(text, name = "注意") {
  document.querySelector("dialog").setAttribute("aria-label", name);
  $("message").textContent = text;
  document.querySelector("dialog").showModal();
}
$("close").onclick = () => document.querySelector("dialog").close();
$("pathHelp").onclick = () =>
  show(
    `表示中のディレクトリからの相対パスを、大文字小文字を区別せずに絞り込みます。空白で区切った条件はすべて満たす必要があります。

例
.go$               .go で終わるファイル
^docs/             docs/ で始まるファイル
^README.md$        README.md だけ
!_test.go$         _test.go で終わるファイルを除く
.go$ !_test.go$    Go ファイルからテストを除く
^docs/ .md$        docs 以下の Markdown

glob でも正規表現でもありません。
* ? . は特別扱いせず、その文字そのものとして探します。
^ は先頭、$ は末尾、! は除外だけが特別な意味を持ちます。

記号なしの条件は連続した部分文字列ではなく、順序を保った飛び飛びの文字にも一致します。
例: mdn は markdown.md に一致します。`,
    "パス条件の書き方",
  );
$("help").onclick = () =>
  show(
    `f  パス     g  grep     Esc  閲覧に戻る
/  ページ内検索    Enter / Shift+Enter  次・前の一致
b  目次を開閉    z  本文のみ表示／解除（Esc でも解除）
j / k  上下スクロール    J / K  次・前のファイル
n / N  次・前の一致      + / -  前後行を増減
e  エディタ    o  開く    y  位置をコピー
ファイル名の見出しで本文を折りたたみ・展開できます。
行番号をクリックして対象行を指定できます。
選択中は「位置」「原文」「Markdown」が選択範囲に対応します。
パスは空白で AND、! で除外、^ で先頭、$ で末尾一致。
grep の .* は正規表現、Aa は大文字小文字の区別です。
grep が空のとき「HTML表示」で Markdown を HTML として連続表示できます。`,
    "キーボード操作と検索方法",
  );

let initial,
  exploration = null,
  displayedExploration = null;
function loadOptions(
  options,
  pageSize = batch,
  maxFile = fileMiB,
  rows = rowLimit,
) {
  $("batch").value = pageSize;
  $("rows").value = rows;
  $("fileMiB").value = maxFile;
  $("exclude").value = (options.Exclude || []).join("\n");
  $("exclude").setCustomValidity("");
  $("respectIgnore").checked = !options.NoIgnore;
}
$("settings").onclick = () => {
  loadOptions(exploration || initial || {});
  $("explore").showModal();
};
$("resetExplore").onclick = () => loadOptions(initial || {}, 600, 1, 30000);
$("cancelExplore").onclick = () => $("explore").close();
$("exclude").oninput = () => $("exclude").setCustomValidity("");
$("exploreForm").onsubmit = (event) => {
  event.preventDefault();
  const names = [...new Set($("exclude").value.split("\n").filter(Boolean))];
  for (const name of names) {
    const path = name.replace(/^\.\//, "").replace(/\/$/, "");
    if (
      /[\\*?\[\]{}!]/.test(path) ||
      path.split("/").some((part) => !part || part === "." || part === "..")
    ) {
      $("exclude").setCustomValidity(
        "ディレクトリ名または ./相対パスを指定してください: " + name,
      );
      $("exclude").reportValidity();
      return;
    }
  }
  $("explore").close();
  const prev = exploration || initial || { NoIgnore: false };
  const noIgnore = !$("respectIgnore").checked;
  const resize =
    rowLimit !== +$("rows").value ||
    batch !== +$("batch").value ||
    fileMiB !== +$("fileMiB").value;
  rowLimit = +$("rows").value;
  batch = +$("batch").value;
  fileMiB = +$("fileMiB").value;
  if (
    noIgnore === prev.NoIgnore &&
    names.join("\n") === (prev.Exclude || []).join("\n")
  ) {
    if (resize) update();
    return;
  }
  exploration = { Exclude: names, NoIgnore: noIgnore };
  update(0, true);
};
function navigate(path) {
  cwd = path;
  update();
}
function breadcrumbs(r) {
  const crumb = $("crumb");
  const root = button(r.Root.split("/").pop() || "/", () => navigate(""));
  root.title = r.Root;
  crumb.replaceChildren(root);
  const parts = cwd ? cwd.split("/") : [];
  parts.forEach((part, i) =>
    crumb.append(
      "/",
      button(part, () => navigate(parts.slice(0, i + 1).join("/"))),
    ),
  );
  $("dirs").replaceChildren(new Option("移動…", ""));
  for (const dir of r.Dirs || []) $("dirs").add(new Option(dir + "/", dir));
  $("dirs").disabled = !r.Dirs?.length;
}
$("dirs").onchange = (e) => {
  if (e.target.value) navigate((cwd ? cwd + "/" : "") + e.target.value);
};
// Remember how far the user explicitly read, even through an empty result.
let pageDepth = 1,
  loadedPages = 0,
  pageScope,
  previousQuery;
let nextQuery,
  checked = 0,
  warnings = [],
  rowLimit = 30000,
  batch = 600,
  fileMiB = 1,
  fileBase = "",
  fileGeneration = 0;
let busy = false;
const pending = new Set();
function requestReload(paths) {
  for (const path of paths) pending.add(path);
  if (!busy && pending.size && previousQuery) {
    const targets = [...pending];
    pending.clear();
    update(0, true, null, targets);
  }
}
const subscribe = liveUpdates(
  () => ({ docs, current }),
  requestReload,
  () => update(0, true),
  toast,
);
function update(
  delay = 0,
  refresh = false,
  continuation = null,
  targets = null,
) {
  busy = true;
  $("more").disabled = true;
  clearTimeout(timer);
  controller?.abort();
  const id = ++generation;
  timer = setTimeout(async () => {
    controller = new AbortController();
    const query = continuation || {
      Batch: batch,
      Rows: rowLimit,
      FileMiB: fileMiB,
      Cwd: cwd,
      Filter: $("filter").value,
      Git: $("git").value,
      Sort: $("sort").value,
      Reverse: pressed("reverse"),
      Grep: $("grep").value,
      Regex: pressed("regex"),
      Case: pressed("exact"),
      Markdown: pressed("html") && !$("grep").value,
      Before: +$("before").value,
      After: +$("after").value,
      Refresh: refresh,
      Exploration: exploration,
    };
    $("count").textContent = "読込中…";
    try {
      const scope = JSON.stringify([
        query.Cwd,
        query.Git,
        query.Batch,
        query.Rows,
        query.FileMiB,
        query.Markdown,
      ]);
      const depth = continuation || scope !== pageScope ? 1 : pageDepth;
      const samePattern =
        previousQuery &&
        ["Grep", "Regex", "Case"].every((k) => previousQuery[k] === query[k]);
      const sameCandidates =
        samePattern &&
        ["Git", "Filter", "Sort", "Reverse", "Exploration", "Markdown"].every(
          (k) => previousQuery[k] === query[k],
        );
      const reuse = new Map();
      if (
        targets &&
        sameCandidates &&
        pageScope === scope &&
        previousQuery.Before === query.Before &&
        previousQuery.After === query.After
      ) {
        for (const d of docs) reuse.set(d.Path, d);
        query.Reload = {
          Paths: targets,
          Keep: [...reuse.keys()],
          Through: nextQuery?.Offset ?? -1,
          Tail: nextQuery?.Resume,
        };
      }
      const targetHits =
        !targets && depth > 1 && sameCandidates
          ? docs.reduce((n, d) => n + d.Hits, 0)
          : 0;
      const {
        result: r,
        next,
        pages,
      } = await loadPages(query, depth, controller.signal, targetHits, reuse);
      delete query.Reload;
      if (next) delete next.Reload;
      if (id !== generation) return;
      const runs = await prepareRuns(r.Docs, reuse, controller.signal);
      if (id !== generation) return;
      initial = r.Initial;
      fileBase = r.ServeBase || "";
      fileGeneration = r.Generation || 0;
      displayedExploration = query.Exploration;
      $("settings").disabled = false;
      $("scopeOptions").hidden = !initial;
      $("settings").title = initial
        ? "このタブの探索条件を変更"
        : "表示件数と単体上限を変更";
      $("settings").textContent = displayedExploration?.NoIgnore
        ? "探索設定 · ignore オフ"
        : "探索設定";
      breadcrumbs(r);
      if (!continuation) {
        checked = 0;
        warnings = [];
      }
      checked += r.Checked;
      warnings = warnings.concat(r.Warnings || []);
      if (pageScope !== scope) pageDepth = 1;
      pageScope = scope;
      loadedPages = continuation ? loadedPages + 1 : pages;
      if (continuation) pageDepth = Math.max(pageDepth, loadedPages);
      $("less").hidden = pageDepth < 2;
      const sorted =
        previousQuery &&
        (previousQuery.Sort !== query.Sort ||
          previousQuery.Reverse !== query.Reverse);
      previousQuery = query;
      nextQuery = next;
      $("more").disabled = false;
      $("more").hidden = !nextQuery;
      $("notice").hidden = true;
      if (r.Resume) r.Docs.at(-1).Partial = true;
      render(r.Docs, continuation, samePattern, { ...gapActions, runs });
      if (sorted) {
        const label = $("sort").selectedOptions[0].textContent;
        const direction =
          query.Sort === "commit"
            ? query.Reverse
              ? "古い順"
              : "新しい順"
            : query.Reverse
              ? "降順"
              : "昇順";
        $("sortStatus").textContent =
          label + "の" + direction + "、" + docs.length + " ファイル";
      }
      $("reload").disabled = !docs.length;
      subscribe(query, r.Push, refresh && !targets);
      $("count").textContent = docs.length + " 表示 / " + r.Total + " 候補";
      updateHitCount();
      $("warnings").hidden = !warnings.length;
      $("warnings").textContent = "注意 " + warnings.length;
      $("warnings").onclick = () => show(warnings.join("\n"));
      if (!r.Limit && checked === r.Total && pageDepth > 1) {
        $("notice").hidden = false;
        $("notice").textContent = loadedPages + " ページ読み込み済み";
      }
      if (r.Limit || checked < r.Total) {
        $("notice").hidden = false;
        $("notice").textContent =
          (r.Limit ? "今回の上限 " + r.Limit + "　" : "") +
          "確認済み " +
          checked +
          " / " +
          r.Total +
          "　未検索 " +
          (nextQuery ? r.Total - r.Next - (r.Resume ? 1 : 0) : 0) +
          "　スキップ " +
          ((nextQuery ? r.Next : r.Total) - checked) +
          (r.Resume ? "　読込途中 1" : "");
      }
    } catch (err) {
      if (id !== generation) return;
      $("notice").hidden = false;
      $("notice").textContent = err.message;
      $("count").textContent = "直前の結果";
    } finally {
      if (id === generation) {
        busy = false;
        requestReload([]);
      }
    }
  }, delay);
}
function syncMarkdownToggle() {
  const disabled = !!$("grep").value;
  $("html").disabled = disabled;
  $("html").title = disabled
    ? "grep 中は Markdown の原文行を表示"
    : "Markdown を HTML として連続表示";
}
for (const id of ["filter", "grep", "before", "after", "both", "sort"]) {
  $(id).oninput = () => {
    if (id === "grep") syncMarkdownToggle();
    if (id === "both") $("before").value = $("after").value = $("both").value;
    if (id === "before" || id === "after")
      $("both").value =
        $("before").value === $("after").value ? $("before").value : "";
    update(160);
  };
}
for (const id of ["regex", "exact", "reverse", "wrap", "html"]) {
  $(id).onclick = () => {
    $(id).ariaPressed = String(!pressed(id));
    if (id === "wrap") {
      reflow(() => view.classList.toggle("nowrap", !pressed(id)));
      return;
    }
    if (id === "reverse") $("reverse").textContent = pressed(id) ? "↓" : "↑";
    update();
  };
}
function textOnly() {
  return document.body.classList.contains("text-only");
}
function setTextOnly(enabled) {
  if (textOnly() === enabled) return;
  reflow(() => document.body.classList.toggle("text-only", enabled));
  view.focus({ preventScroll: true });
  if (!enabled && !$("sidebar").hidden) revealCurrentEntry();
}

$("toggle").onclick = () => {
  const side = $("sidebar");
  if (side.contains(document.activeElement))
    view.focus({ preventScroll: true });
  reflow(() => {
    side.hidden = !side.hidden;
    $("toggle").setAttribute("aria-expanded", String(!side.hidden));
    $("toggle").title = side.hidden ? "目次を開く (b)" : "目次を閉じる (b)";
  });
  if (!side.hidden) revealCurrentEntry();
};
syncMarkdownToggle();
$("git").onchange = () => update(0, true);
$("refresh").onclick = () => update(0, true);

let lastPath;
$("less").onclick = () => {
  pageDepth = 1;
  update();
};
$("more").onclick = () => update(0, false, nextQuery);
function read(d, start, end) {
  return post("/range", {
    Path: d.Path,
    Version: d.Version,
    Start: start,
    End: end,
    Exploration: displayedExploration,
  });
}
const saved = new Expansions();
const gapActions = {
  onExpand: find.refresh,
  saved,
  read,
  report: show,
  remember(doc, chunk) {
    saved.remember(doc, chunk);
    $("collapse").hidden = false;
  },
};
$("collapse").onclick = () => {
  saved.clear();
  $("collapse").hidden = true;
  update();
};
function reflow(change) {
  const anchor = capture(view, docs);
  change();
  restore(view, docs, sections, anchor);
  syncViewport();
  // Offscreen blocks may exchange estimated and measured heights after layout.
  // Only correct the same reading position, never undo a subsequent navigation.
  const recorded = readingAnchor;
  const top = view.scrollTop;
  requestAnimationFrame(() =>
    requestAnimationFrame(() => {
      if (
        readingAnchor === recorded &&
        view.scrollTop === top &&
        anchor &&
        view.scrollLeft === anchor.left
      ) {
        restore(view, docs, sections, anchor);
        syncViewport();
      }
    }),
  );
}

// File folds belong to this tab and path, independent of query and content revision.
const folded = new Map();
function applyFold(section, entry, doc) {
  const closed = folded.has(doc.Path);
  section.classList.toggle("folded", closed);
  entry.classList.toggle("folded", closed);
  const control = section.querySelector(".fold");
  if (!control) return;
  control.setAttribute("aria-expanded", String(!closed));
  control.title = closed ? "ファイルを展開" : "ファイルを折りたたむ";
  control.setAttribute("aria-label", control.title + " " + doc.Path);
}

function toggleFold(section) {
  const i = Number(section.dataset.index);
  const doc = docs[i];
  const active = marks[activeHit];
  const pinned = section.offsetTop < view.scrollTop;
  const target = folded.get(doc.Path);
  if (!folded.delete(doc.Path)) folded.set(doc.Path, i === current ? line : 1);
  applyFold(section, list.children[i], doc);
  if (pinned) view.scrollTop = section.offsetTop;
  if (i === current) select(i, nearestRow(section, target));
  syncViewport();
  collectMarks();
  activeHit = active ? marks.indexOf(active) : -1;
  if (activeHit < 0) active?.classList.remove("active");
  updateHitCount();
}

function collectMarks() {
  find.refresh();
  marks = [...view.querySelectorAll("section:not(.folded) mark")];
  const hidden = docs.reduce(
    (n, d) => n + (folded.has(d.Path) ? d.Hits : 0),
    0,
  );
  $("hits").title = hidden
    ? "折りたたみ中の " + hidden + " 件を除く"
    : "表示中の一致数";
}

const gallery = previews(view);
$("images").onclick = () => {
  const enabled = !pressed("images");
  $("images").ariaPressed = String(enabled);
  const anchor = sections.findLast((s) => s.offsetTop <= view.scrollTop + 1);
  const offset = anchor && view.scrollTop - anchor.offsetTop;
  if (enabled)
    docs.forEach((d, i) => gallery.add(sections[i], d, displayedExploration));
  else gallery.clear();
  if (anchor)
    view.scrollTop =
      anchor.offsetTop + Math.min(offset, anchor.offsetHeight - 1);
  syncViewport();
};

function updateHitCount() {
  $("hits").textContent =
    activeHit < 0 ? marks.length + " 件" : activeHit + 1 + "/" + marks.length;
}
// Keep unchanged controls connected when a live update changes file order.
function place(parent, child, i) {
  const before = parent.children[i] ?? null;
  if (child === before) return;
  if (child.isConnected && parent.moveBefore) parent.moveBefore(child, before);
  else parent.insertBefore(child, before);
}

function render(next, continuation, samePattern, gapsUI) {
  const append = continuation && docs.length > 0;
  if (continuation?.Resume) {
    const part = next.shift();
    const prev = docs.at(-1);
    if (!prev || prev.Path !== part.Path || prev.Version !== part.Version)
      throw Error("表示中のファイルと一致しません。再読み込みしてください");
    part.Hits += prev.Hits;
    appendChunks(sections.at(-1), part, continuation.Resume.Line, gapsUI);
    part.Chunks = [...prev.Chunks, ...part.Chunks];
    part.Marks = { ...prev.Marks, ...part.Marks };
    docs[docs.length - 1] = part;
  }
  const active =
    !append && samePattern ? captureMatch(marks[activeHit], docs) : null;
  const anchor = append ? null : capture(view, docs);
  lastPath = docs[current]?.Path ?? lastPath;
  const oldLine = line;
  const retained = new Map();
  const entries = new Map();
  const focused = document.activeElement;
  if (!append && docs.length) {
    const existing = new Set(next);
    docs.forEach((doc, i) => {
      if (existing.has(doc)) {
        retained.set(doc, sections[i]);
        entries.set(doc, list.children[i]);
      }
    });
    marks[activeHit]?.classList.remove("active");
  }
  if (!append) {
    gallery.clear(new Set(retained.values()));
    if (retained.size) {
      list.children[viewport]?.classList.remove("active");
      list.children[viewport]?.removeAttribute("aria-current");
      const oldEntries = Array.from(list.children);
      docs.forEach((doc, i) => {
        if (!retained.has(doc)) {
          sections[i].remove();
          oldEntries[i].remove();
        }
      });
    } else {
      list.replaceChildren();
      view.replaceChildren();
    }
    docs = [];
    sections = [];
    activeHit = -1;
  }
  const deferLayout =
    append || next.reduce((sum, d) => sum + d.Count, 0) > 1500;
  for (const d of next) {
    const i = docs.length;
    docs.push(d);
    const rel = d.Path.slice(cwd ? cwd.length + 1 : 0);
    let entry = entries.get(d);
    if (!entry) {
      entry = node("button", rel);
      entry.title = d.Path;
      if (d.BinaryBytes) entry.prepend(node("span", fileSize(d.BinaryBytes)));
    }
    entry.onclick = () => jump(i);
    place(list, entry, i);
    const section =
      retained.get(d) ?? sectionFor(d, i, rel, deferLayout, gapsUI);
    section.dataset.index = i;
    applyFold(section, entry, d);
    if (!retained.has(d) && pressed("images"))
      gallery.add(section, d, displayedExploration);
    sections.push(section);
    place(view, section, i);
  }
  if (
    focused?.isConnected &&
    document.activeElement === document.body &&
    focused !== document.body
  )
    focused.focus({ preventScroll: true });
  $("collapse").hidden = !saved.size;
  collectMarks();
  if (append) return;
  activeHit = findMatch(active, docs, sections, marks);
  marks[activeHit]?.classList.add("active");
  view.scrollLeft = 0;
  const idx = docs.findIndex((d) => d.Path === lastPath);
  if (!docs.length) {
    view.append(node("p", "該当するファイルはありません"));
    readingAnchor = null;
    $("location").textContent = "";
    return;
  }
  if (restore(view, docs, sections, anchor)) {
    const i = idx < 0 ? docs.findIndex((d) => d.Path === anchor.path) : idx;
    select(i, nearestRow(sections[i], idx < 0 ? anchor.line : oldLine));
    syncViewport();
  } else jump(Math.max(0, idx), idx < 0 ? 0 : oldLine);
}
let viewport = 0;
function follow(i) {
  list.children[viewport]?.classList.remove("active");
  list.children[viewport]?.removeAttribute("aria-current");
  viewport = i;
  const entry = list.children[i];
  entry.classList.add("active");
  entry.setAttribute("aria-current", "location");
  if (!textOnly() && !$("sidebar").hidden) revealCurrentEntry();
}
function revealCurrentEntry() {
  const entry = list.children[viewport];
  if (!entry) return;
  const rect = entry.getBoundingClientRect(),
    box = list.getBoundingClientRect();
  if (rect.top < box.top || rect.bottom > box.bottom)
    entry.scrollIntoView({ block: "nearest" });
}
function select(i, row) {
  follow(i);
  selected?.classList.remove("current");
  current = i;
  selected = row;
  line = +(row?.dataset.line || 1);
  row?.classList.add("current");
  const rendered = !!docs[i].HTML;
  const noLine = !!docs[i].BinaryBytes || folded.has(docs[i].Path) || rendered;
  for (const id of ["pos", "raw", "md"]) $(id).disabled = noLine;
  $("edit").disabled = !!docs[i].BinaryBytes || folded.has(docs[i].Path);
  $("browse").disabled = !fileBase || !fileGeneration;
  $("location").textContent = docs[i].Path + (noLine ? "" : ":" + line);
  $("location").title = $("location").textContent;
}
let alignedTop = -1;
let readingAnchor = null;
let readingWidth = view.clientWidth;
function recordViewport() {
  alignedTop = view.scrollTop;
  readingWidth = view.clientWidth;
  readingAnchor = capture(view, docs);
}
new ResizeObserver(() => {
  if (readingWidth === view.clientWidth) return;
  restore(view, docs, sections, readingAnchor);
  syncViewport();
}).observe(view);
function align(el) {
  view.scrollTop +=
    (el.getBoundingClientRect().top - view.getBoundingClientRect().top) /
      (view.currentCSSZoom || 1) -
    44;
}
function nearestRow(section, target) {
  if (section.classList.contains("folded")) return null;
  if (target) {
    const exact = section.querySelector('[data-line="' + target + '"]');
    if (exact) return exact;
  }
  let row = section.querySelector(".line");
  if (target) {
    for (const candidate of section.querySelectorAll(".line")) {
      if (
        Math.abs(+candidate.dataset.line - target) <
        Math.abs(+row.dataset.line - target)
      )
        row = candidate;
    }
  }
  return row;
}
function jump(i, target = 0) {
  const section = sections[i];
  if (!section) return;
  const row = nearestRow(section, target);
  select(i, row);
  if (target && row) align(row);
  else view.scrollTop = section.offsetTop;
  recordViewport();
}
function assetPath(href) {
  try {
    const url = new URL(href, location.href);
    const parts = url.pathname.split("/");
    if (url.origin !== location.origin || parts[1] !== "assets") return "";
    return parts
      .slice(3)
      .map((part) => decodeURIComponent(part))
      .join("/");
  } catch {
    return "";
  }
}
view.onclick = (e) => {
  const mdLink = e.target.closest(".rendered-markdown a.folio-md-link");
  if (mdLink) {
    const target = assetPath(mdLink.getAttribute("href"));
    const i = docs.findIndex((d) => d.Path === target);
    if (i >= 0) {
      e.preventDefault();
      jump(i);
      let hash = "";
      try {
        hash = decodeURIComponent(
          new URL(mdLink.getAttribute("href"), location.href).hash.slice(1),
        );
      } catch {}
      const target = hash && document.getElementById(hash);
      if (target && sections[i].contains(target)) {
        target.scrollIntoView();
        recordViewport();
      }
      return;
    }
  }
  const renderedSection = e.target.closest(".rendered-markdown");
  if (renderedSection) {
    select(+renderedSection.closest("section").dataset.index, null);
    return;
  }
  const heading = e.target.closest("h2");
  if (
    heading?.querySelector(".fold") &&
    (!heading.parentElement.classList.contains("binary") || pressed("images"))
  ) {
    toggleFold(heading.parentElement);
    return;
  }
  const binary = e.target.closest("section.binary");
  if (binary && getSelection().isCollapsed) select(+binary.dataset.index, null);
  const row = e.target.closest(".line");
  if (row && getSelection().isCollapsed)
    select(+row.closest("section").dataset.index, row);
};
function syncViewport() {
  recordViewport();
  const i = sections.findLastIndex((s) => s.offsetTop <= view.scrollTop + 1);
  if (i < 0) return;
  if (i !== viewport) follow(i);
}
view.onscroll = () => {
  if (readingWidth === view.clientWidth && view.scrollTop !== alignedTop)
    syncViewport();
};
function match(delta) {
  if (!marks.length) return;
  marks[activeHit]?.classList.remove("active");
  if (activeHit < 0) activeHit = delta > 0 ? -1 : 0;
  activeHit = (activeHit + delta + marks.length) % marks.length;
  const mark = marks[activeHit];
  mark.classList.add("active");
  const row = mark.closest(".line");
  select(+row.closest("section").dataset.index, row);
  align(mark);
  mark.scrollIntoView({ block: "nearest", inline: "nearest" });
  recordViewport();
  updateHitCount();
}
$("back").onclick = () => jump(viewport - 1);
$("forward").onclick = () => jump(viewport + 1);
$("next").onclick = () => match(1);
$("prev").onclick = () => match(-1);

document.addEventListener("copy", (e) => {
  if (document.activeElement.matches("input,textarea")) return;
  const parts = groups(view, docs);
  if (!parts.length) return;
  e.clipboardData.setData("text/plain", format(parts, "raw"));
  e.preventDefault();
});
async function copy(mode, all = false) {
  if (!docs.length) return;
  const d = docs[current];
  if (!all && d.HTML && ["pos", "raw", "md"].includes(mode)) {
    toast("HTML表示中は行単位でコピーできません");
    return;
  }
  let parts = groups(view, docs, all);
  if (all && ["pos", "raw", "md"].includes(mode) && docs.some((d) => d.HTML)) {
    const lineParts = parts;
    parts = [];
    try {
      for (const doc of docs) {
        if (doc.HTML) {
          if (folded.has(doc.Path)) continue;
          const lines = [];
          for (let start = 0; start < doc.Count; start += 2000) {
            const chunk = await read(
              doc,
              start,
              Math.min(doc.Count, start + 2000),
            );
            lines.push(...chunk.Lines);
          }
          parts.push({ path: doc.Path, start: 1, end: lines.length, lines });
        } else {
          parts.push(...lineParts.filter((part) => part.path === doc.Path));
        }
      }
    } catch (err) {
      show(err.message);
      return;
    }
  }
  if (
    !parts.length &&
    mode !== "path" &&
    mode !== "paths" &&
    (all || d.BinaryBytes || folded.has(d.Path))
  ) {
    toast("コピーする原文がありません");
    return;
  }
  if (!parts.length && !all && !d.BinaryBytes && !folded.has(d.Path))
    parts.push({
      path: d.Path,
      start: line,
      end: line,
      lines: [selected?.querySelector("code").textContent || ""],
    });
  const text =
    mode === "path"
      ? d.Path
      : mode === "paths"
        ? docs.map((d) => d.Path).join("\n")
        : format(parts, mode);
  try {
    await navigator.clipboard.writeText(text);
    toast("コピーしました");
  } catch (err) {
    show(err.message);
  }
}
for (const id of ["path", "pos", "raw", "md"]) {
  $(id).onmousedown = (e) => e.preventDefault();
  $(id).onclick = () => copy(id);
}
$("bulk").onchange = (e) => {
  copy(e.target.value, true);
  e.target.selectedIndex = 0;
};
$("browse").onclick = () => {
  const d = docs[current];
  if (!d || !fileBase || !fileGeneration) return;
  const path = d.Path.split("/").map(encodeURIComponent).join("/");
  window.open(
    fileBase + "/files/" + fileGeneration + "/" + path,
    "_blank",
    "noopener",
  );
};
for (const id of ["edit", "open"])
  $(id).onclick = async () => {
    if (!docs[current]) return;
    try {
      await post("/action", {
        Command: id,
        Exploration: displayedExploration,
        Path: docs[current].Path,
        Line: line,
      });
    } catch (err) {
      show(err.message);
    }
  };
document.addEventListener("keydown", (e) => {
  if (
    e.isComposing ||
    e.keyCode === 229 ||
    e.metaKey ||
    e.ctrlKey ||
    e.altKey ||
    document.querySelector("dialog[open]")
  )
    return;
  if (e.key === "Escape") {
    if (find.close()) return;
    setTextOnly(false);
    view.focus();
    return;
  }
  if (e.target.matches("input,select,textarea") || e.target.isContentEditable)
    return;
  switch (e.key) {
    case "z":
      if (!e.repeat) {
        find.close();
        setTextOnly(!textOnly());
      }
      break;
    case "b":
      if (e.repeat) break;
      if (textOnly()) {
        setTextOnly(false);
        if (!$("sidebar").hidden) break;
      }
      $("toggle").click();
      break;
    case "/":
      find.open();
      break;
    case "f":
    case "g":
      setTextOnly(false);
      $(e.key === "f" ? "filter" : "grep").focus();
      break;
    case "j":
    case "k":
      view.scrollBy(0, e.key === "j" ? 80 : -80);
      break;
    case "J":
    case "K":
      jump(viewport + (e.key === "J" ? 1 : -1));
      break;
    case "n":
    case "N":
      match(e.key === "n" ? 1 : -1);
      break;
    case "+":
    case "-":
      for (const id of ["before", "after"])
        $(id).value = Math.max(0, +$(id).value + (e.key === "+" ? 1 : -1));
      $("before").oninput();
      break;
    case "e":
      $("edit").click();
      break;
    case "o":
      $("open").click();
      break;
    case "y":
      copy("pos");
      break;
    case "?":
      $("help").click();
      break;
    default:
      return;
  }
  e.preventDefault();
});
update();
