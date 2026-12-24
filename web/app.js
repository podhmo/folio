"use strict";
const $ = (id) => document.getElementById(id);
const view = $("view"),
  list = $("list");
const node = (name, text, cls) => {
  const el = document.createElement(name);
  if (text != null) el.textContent = text;
  if (cls) el.className = cls;
  return el;
};
function button(text, click, cls) {
  const el = node("button", text, cls);
  el.onclick = click;
  return el;
}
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
function show(text) {
  $("message").textContent = text;
  document.querySelector("dialog").showModal();
}
$("close").onclick = () => document.querySelector("dialog").close();
$("help").onclick = () =>
  show(`f  パス     /  grep     Esc  閲覧に戻る
j / k  上下スクロール    J / K  次・前のファイル
n / N  次・前の一致      + / -  前後行を増減
e  エディタ    o  開く    y  位置をコピー
行番号をクリックして対象行を指定できます。
選択中は「位置」「原文」「Markdown」が選択範囲に対応します。
パスは空白で AND、! で除外、^ で先頭、$ で末尾一致。
grep の .* は正規表現、Aa は大文字小文字の区別です。`);

async function post(url, body, signal) {
  const res = await fetch(url, {
    method: "POST",
    headers: { "X-Folio": "1", "Content-Type": "application/json" },
    body: JSON.stringify(body),
    signal,
  });
  if (!res.ok) throw Error(await res.text());
  return res.status === 204 ? null : res.json();
}
let initial,
  exploration = null,
  displayedExploration = null;
function loadOptions(options) {
  $("exclude").value = (options.Exclude || []).join("\n");
  $("exclude").setCustomValidity("");
  $("respectIgnore").checked = !options.NoIgnore;
}
$("settings").onclick = () => {
  loadOptions(exploration || initial);
  $("explore").showModal();
};
$("resetExplore").onclick = () => loadOptions(initial);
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
  const prev = exploration || initial;
  const noIgnore = !$("respectIgnore").checked;
  if (
    noIgnore === prev.NoIgnore &&
    names.join("\n") === (prev.Exclude || []).join("\n")
  )
    return;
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
function update(delay = 0, refresh = false) {
  clearTimeout(timer);
  controller?.abort();
  const id = ++generation;
  timer = setTimeout(async () => {
    controller = new AbortController();
    const query = {
      Cwd: cwd,
      Filter: $("filter").value,
      Sort: $("sort").value,
      Reverse: pressed("reverse"),
      Grep: $("grep").value,
      Regex: pressed("regex"),
      Case: pressed("exact"),
      Before: +$("before").value,
      After: +$("after").value,
      Refresh: refresh,
      Exploration: exploration,
    };
    $("notice").hidden = true;
    $("count").textContent = "読込中…";
    try {
      const r = await post("/view", query, controller.signal);
      if (id !== generation) return;
      initial = r.Initial;
      displayedExploration = query.Exploration;
      $("settings").disabled = !initial;
      $("settings").title = initial
        ? "このタブの探索条件を変更"
        : "ファイル指定では探索しません";
      $("settings").textContent = displayedExploration?.NoIgnore
        ? "探索設定 · ignore オフ"
        : "探索設定";
      breadcrumbs(r);
      $("count").textContent = r.Docs.length + " 表示 / " + r.Total + " 候補";
      $("hits").textContent = r.Hits + " 件";
      const warnings = r.Warnings || [];
      $("warnings").hidden = !warnings.length;
      $("warnings").textContent = "注意 " + warnings.length;
      $("warnings").onclick = () => show(warnings.join("\n"));
      if (r.Limit || r.Checked < r.Total) {
        $("notice").hidden = false;
        $("notice").textContent =
          (r.Limit ? "上限 " + r.Limit + "　" : "") +
          "確認済み " +
          r.Checked +
          " / " +
          r.Total +
          "　未検索・スキップ " +
          (r.Total - r.Checked);
      }
      render(r.Docs);
    } catch (err) {
      if (id !== generation) return;
      $("notice").hidden = false;
      $("notice").textContent = err.message;
      $("count").textContent = "直前の結果";
    }
  }, delay);
}
for (const id of ["filter", "grep", "before", "after", "both", "sort"]) {
  $(id).oninput = () => {
    if (id === "both") $("before").value = $("after").value = $("both").value;
    if (id === "before" || id === "after")
      $("both").value =
        $("before").value === $("after").value ? $("before").value : "";
    update(160);
  };
}
for (const id of ["regex", "exact", "reverse", "wrap"]) {
  $(id).onclick = () => {
    $(id).ariaPressed = String(!pressed(id));
    if (id === "wrap") {
      view.classList.toggle("nowrap", !pressed(id));
      jump(current, line);
      return;
    }
    if (id === "reverse") $("reverse").textContent = pressed(id) ? "↓" : "↑";
    update();
  };
}
$("toggle").onclick = () => {
  const side = document.querySelector("aside");
  side.hidden = !side.hidden;
};
$("refresh").onclick = () => update(0, true);

function rows(d, start, end) {
  const frag = document.createDocumentFragment();
  for (let i = start; i < end; i++) {
    const row = node("div", null, "line");
    row.dataset.line = i + 1;
    const code = node("code");
    if (d.Marks[i])
      d.Marks[i].forEach((s, j) => code.append(j % 2 ? node("mark", s) : s));
    else code.textContent = d.Lines[i];
    row.append(code);
    frag.append(row);
  }
  return frag;
}
function gap(section, d, start, end) {
  if (end <= start) return;
  const el = button(
    "＋　" + (end - start) + " 行省略",
    () => el.replaceWith(rows(d, start, end)),
    "gap",
  );
  section.append(el);
}
let lastPath;
function render(next) {
  lastPath = docs[current]?.Path ?? lastPath;
  const oldLine = line;
  docs = next;
  activeHit = -1;
  list.replaceChildren();
  view.replaceChildren();
  const deferLayout = docs.reduce((sum, d) => sum + d.Lines.length, 0) > 1500;
  sections = docs.map((d, i) => {
    const rel = d.Path.slice(cwd ? cwd.length + 1 : 0);
    const entry = button(rel, () => jump(i));
    entry.title = d.Path;
    list.append(entry);
    const section = node("section");
    section.dataset.index = i;
    const title = node("h2", rel);
    title.prepend(
      node(
        "span",
        d.Lines.length + " 行" + (d.Hits ? "　" + d.Hits + " 件" : ""),
      ),
    );
    title.title = d.Path;
    section.append(title);
    let last = 0;
    for (const { Start, End } of d.Ranges) {
      gap(section, d, last, Start);
      section.append(rows(d, Start, End));
      last = End;
    }
    gap(section, d, last, d.Lines.length);
    // Keep all source nodes searchable. Estimate offscreen height before wrapping.
    if (deferLayout) {
      const count = d.Ranges.reduce((n, r) => n + r.End - r.Start, 0);
      const gaps = section.childElementCount - count - 1;
      section.style.containIntrinsicHeight =
        "auto " + (45 + count * 22.4 + gaps * 30) + "px";
      section.style.contentVisibility = "auto";
    }
    view.append(section);
    return section;
  });
  marks = [...view.querySelectorAll("mark")];
  view.scrollLeft = 0;
  const idx = docs.findIndex((d) => d.Path === lastPath);
  if (!docs.length) {
    view.append(node("p", "該当するファイルはありません"));
    $("location").textContent = "";
    return;
  }
  jump(Math.max(0, idx), idx < 0 ? 0 : oldLine);
}
function select(i, row) {
  list.children[current]?.classList.remove("active");
  selected?.classList.remove("current");
  current = i;
  selected = row;
  line = +(row?.dataset.line || 1);
  row?.classList.add("current");
  const entry = list.children[i];
  entry.classList.add("active");
  const rect = entry.getBoundingClientRect(),
    box = list.getBoundingClientRect();
  if (rect.top < box.top || rect.bottom > box.bottom)
    entry.scrollIntoView({ block: "nearest" });
  $("location").textContent = docs[i].Path + ":" + line;
  $("location").title = $("location").textContent;
}
let alignedTop = -1;
function align(el) {
  view.scrollTop +=
    el.getBoundingClientRect().top - view.getBoundingClientRect().top - 44;
}
function jump(i, target = 0) {
  const section = sections[i];
  if (!section) return;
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
  select(i, row);
  if (target && row) align(row);
  else view.scrollTop = section.offsetTop;
  alignedTop = view.scrollTop;
}
view.onclick = (e) => {
  const row = e.target.closest(".line");
  if (row && getSelection().isCollapsed)
    select(+row.parentNode.dataset.index, row);
};
view.onscroll = () => {
  if (view.scrollTop === alignedTop) return;
  alignedTop = -1;
  const i = sections.findLastIndex((s) => s.offsetTop <= view.scrollTop + 1);
  if (i < 0) return;
  const box = view.getBoundingClientRect();
  const row = document
    .elementFromPoint(box.left + 15, box.top + 50)
    ?.closest(".line");
  if (row?.parentNode === sections[i]) select(i, row);
  else if (current !== i) select(i, sections[i].querySelector(".line"));
};
function match(delta) {
  if (!marks.length) return;
  marks[activeHit]?.classList.remove("active");
  if (activeHit < 0) activeHit = delta > 0 ? -1 : 0;
  activeHit = (activeHit + delta + marks.length) % marks.length;
  const mark = marks[activeHit];
  mark.classList.add("active");
  const row = mark.closest(".line");
  select(+row.parentNode.dataset.index, row);
  align(mark);
  mark.scrollIntoView({ block: "nearest", inline: "nearest" });
  alignedTop = view.scrollTop;
  $("hits").textContent = activeHit + 1 + "/" + marks.length;
}
$("back").onclick = () => jump(current - 1);
$("forward").onclick = () => jump(current + 1);
$("next").onclick = () => match(1);
$("prev").onclick = () => match(-1);

// DOM Range and String.slice both use UTF-16 offsets, including inside marks.
function offset(code, container, index, fallback) {
  if (!code.contains(container)) return fallback;
  const part = document.createRange();
  part.selectNodeContents(code);
  part.setEnd(container, index);
  return part.toString().length;
}
function groups(all = false) {
  const selection = getSelection();
  const range =
    !all && !selection.isCollapsed && selection.rangeCount
      ? selection.getRangeAt(0)
      : null;
  const chunks = [];
  if (!all && (!range || !view.contains(range.commonAncestorContainer)))
    return chunks;
  for (const code of view.querySelectorAll("code")) {
    if (range && !range.intersectsNode(code)) continue;
    const row = code.parentNode;
    const d = docs[row.parentNode.dataset.index],
      n = +row.dataset.line;
    let s = d.Lines[n - 1];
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
function format(chunks, mode) {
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
document.addEventListener("copy", (e) => {
  if (document.activeElement.matches("input,textarea")) return;
  const parts = groups();
  if (!parts.length) return;
  e.clipboardData.setData("text/plain", format(parts, "raw"));
  e.preventDefault();
});
async function copy(mode, all = false) {
  if (!docs.length) return;
  const d = docs[current];
  const parts = groups(all);
  if (!parts.length && !all)
    parts.push({
      path: d.Path,
      start: line,
      end: line,
      lines: [d.Lines[line - 1] || ""],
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
    view.focus();
    return;
  }
  if (e.target.matches("input,select,textarea") || e.target.isContentEditable)
    return;
  switch (e.key) {
    case "f":
      $("filter").focus();
      break;
    case "/":
      $("grep").focus();
      break;
    case "j":
    case "k":
      view.scrollBy(0, e.key === "j" ? 80 : -80);
      break;
    case "J":
    case "K":
      jump(current + (e.key === "J" ? 1 : -1));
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
