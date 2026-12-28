"""Optional smoke test. Run from repository root with Python Playwright and Chromium."""
import json
import os
import pathlib
import shutil
import subprocess
import sys
import tempfile

from playwright.sync_api import expect, sync_playwright


def check_page_search(page):
    page.keyboard.press("Escape")
    page.keyboard.press("n")
    expect(page.locator("#hits")).to_have_text("1/2")
    page.keyboard.press("z")
    page.keyboard.press("/")
    expect(page.locator("header")).to_be_hidden()
    field = page.locator("#findText")
    expect(field).to_be_focused()
    count = page.locator("#findCount")
    def highlighted():
        return page.evaluate("String([...CSS.highlights.get('page-match')][0])")
    def match_count():
        return page.evaluate("CSS.highlights.get('page-matches')?.size || 0")

    field.fill("C W")
    expect(count).to_have_text("1/1")
    assert highlighted() == "c W"  # crosses the grep mark boundary
    expect(page.locator("#hits")).to_have_text("1/2")
    field.fill("string")
    expect(count).to_have_text("1/4")
    assert match_count() == 4
    assert page.evaluate("""() => {
        const all = CSS.highlights.get('page-matches');
        const active = CSS.highlights.get('page-match');
        window.previousMatches = all;
        return active.priority > all.priority && [...all].every(r =>
            r.startContainer.data.slice(r.startOffset, r.endOffset) === 'string');
    }""")
    page.keyboard.press("Shift+Enter")
    expect(count).to_have_text("4/4")
    assert page.evaluate("""() => {
        const last = [...window.previousMatches].at(-1);
        const [active] = CSS.highlights.get('page-match');
        return window.previousMatches === CSS.highlights.get('page-matches') &&
            active.startContainer === last.startContainer && active.startOffset === last.startOffset;
    }""")
    page.evaluate("delete window.previousMatches")
    page.keyboard.press("Enter")
    expect(count).to_have_text("1/4")
    field.fill("[")
    expect(count).to_have_text("1/1")
    field.fill("Fields")
    expect(count).to_have_text("0 件")
    assert match_count() == 0
    page.locator(".gap").nth(1).click()
    expect(count).to_have_text("1/1")
    assert highlighted() == "Fields"
    assert match_count() == 1
    page.click("h2 .fold")
    expect(count).to_have_text("0 件")
    assert match_count() == 0
    page.click("h2 .fold")
    expect(count).to_have_text("1/1")
    field.focus()
    page.keyboard.press("Escape")
    expect(page.locator("#findBar")).to_be_hidden()
    expect(page.locator("header")).to_be_hidden()
    assert not page.evaluate("CSS.highlights.has('page-match')")
    assert match_count() == 0
    expect(page.locator("#grep")).to_have_value("^func ")
    expect(page.locator("#hits")).to_have_text("2 件")
    page.keyboard.press("Escape")
    with page.expect_response("**/view"):
        page.click("#collapse")
    expect(page.locator("code")).to_have_count(2)


def check(page, record, sample):
    def fill(name, value):
        with page.expect_response("**/view"):
            page.fill("#" + name, value)
        expect(page.locator("#count")).not_to_have_text("読込中…")

    def clipboard():
        return page.evaluate("navigator.clipboard.readText()")

    expect(page.locator("section")).to_have_count(5)
    for button, name in [("#help", "キーボード操作と検索方法"), ("#pathHelp", "パス条件の書き方"), ("#reload", "ファイルを再読み込み")]:
        page.click(button)
        expect(page.get_by_role("dialog", name=name)).to_be_visible()
        page.keyboard.press("Escape")
        expect(page.locator(button)).to_be_focused()
    page.click("#help")
    key_help = page.locator("#keyHelp")
    expect(key_help.locator("h4")).to_have_text(["入力と検索", "移動と表示", "ファイル操作"])
    expect(key_help).to_contain_text("ページ内検索")
    expect(key_help).to_contain_text("パスラベル横の ? から確認できます")
    columns = "getComputedStyle(document.querySelector('.help-columns')).gridTemplateColumns.split(' ').length"
    assert page.evaluate(columns) == 3
    page.set_viewport_size({"width": 390, "height": 760})
    assert page.evaluate(columns) == 1
    expect(key_help).to_be_visible()
    page.set_viewport_size({"width": 1160, "height": 760})
    page.keyboard.press("Escape")
    page.click("#pathHelp")
    path_help = page.locator("#pathHelpDialog")
    expect(path_help.locator("h4")).to_have_text(["実用例", "パターンの意味"])
    expect(path_help).to_contain_text("skillhub-latest/aaa/references/scoping.md")
    expect(path_help).to_contain_text("glob でも正規表現でもありません")
    path_columns = "getComputedStyle(document.querySelector('.path-help-grid')).gridTemplateColumns.split(' ').length"
    assert page.evaluate(path_columns) == 2
    page.set_viewport_size({"width": 390, "height": 760})
    assert page.evaluate(path_columns) == 1
    expect(path_help).to_be_visible()
    page.set_viewport_size({"width": 1160, "height": 760})
    page.keyboard.press("Escape")
    page.set_viewport_size({"width": 390, "height": 760})
    page.click("#pathHelp")
    expect(path_help).to_be_visible()
    assert page.evaluate("document.querySelector('#pathHelpDialog').scrollTop") == 0
    assert page.evaluate("document.activeElement.id") == "pathHelpDialog"
    page.keyboard.press("Escape")
    expect(page.locator("#pathHelp")).to_be_focused()
    page.set_viewport_size({"width": 1160, "height": 760})
    expect(page.locator("#sortStatus")).to_be_empty()
    page.click("#forward")
    page.click("#forward")
    expect(page.locator("#location")).to_have_text("example.html:1")
    page.keyboard.press("J")
    expect(page.locator("#location")).to_have_text("parser/parser.go:1")
    fill("filter", ".go$ !_test.go$")
    fill("both", "0")
    fill("grep", "^func ")
    expect(page.locator("mark")).to_have_count(2)
    check_page_search(page)
    # Split a single grep result at a file-relative line boundary.
    page.click("#settings")
    page.fill("#rows", "1")
    page.click("#applyExplore")
    expect(page.locator("code")).to_have_count(1)
    expect(page.locator("#notice")).to_contain_text("読込途中 1")
    expect(page.locator(".gap")).to_have_count(1)
    page.click("h2 .fold")
    page.click("#more")
    expect(page.locator("#more")).to_be_hidden()
    expect(page.locator("h2 .fold")).to_have_attribute("aria-expanded", "false")
    expect(page.locator("code:visible")).to_have_count(0)
    expect(page.locator("#hits")).to_have_text("0 件")
    page.click("h2 .fold")
    expect(page.locator("#list button")).to_have_count(1)
    expect(page.locator("h2")).to_have_count(1)
    expect(page.locator(".gap")).to_have_count(3)
    expect(page.locator("mark")).to_have_count(2)
    assert page.locator(".line").evaluate_all("els=>els.map(e=>+e.dataset.line)")==[6,11]
    page.click("#settings")
    page.fill("#rows", "30000")
    with page.expect_response("**/view"):
        page.click("#applyExplore")
    expect(page.locator("#count")).to_contain_text("1 表示")
    page.click("#next")
    page.click("#next")
    expect(page.locator("#location")).to_have_text("parser/parser.go:11")
    page.select_option("#dirs", "parser")
    expect(page.locator("#crumb")).to_contain_text("parser")
    page.select_option("#sort", "size")
    expect(page.locator("#count")).to_contain_text("1 表示")
    page.click("#settings")
    defaults = page.input_value("#exclude")
    assert "node_modules" in defaults and "cache" in defaults
    page.fill("#exclude", "../other")
    page.click("#applyExplore")
    expect(page.locator("#explore")).to_be_visible()
    page.fill("#exclude", ".git")
    page.uncheck("#respectIgnore")
    page.click("#applyExplore")
    expect(page.locator("section")).to_have_count(4)
    expect(page.locator("#location")).to_have_text("parser/parser.go:11")
    expect(page.locator("#filter")).to_have_value(".go$ !_test.go$")
    expect(page.locator("#sort")).to_have_value("size")
    expect(page.locator("#grep")).to_have_value("^func ")
    expect(page.locator("#both")).to_have_value("0")
    page.click("#settings")
    page.fill("#exclude", "./parser")
    page.click("#applyExplore")
    expect(page.locator("section")).to_have_count(0)
    page.click("#settings")
    page.click("#resetExplore")
    expect(page.locator("#batch")).to_have_value("600")
    expect(page.locator("#batch")).to_have_attribute("max", "2000")
    expect(page.locator("#exclude")).to_have_value(defaults)
    expect(page.locator("#respectIgnore")).to_be_checked()
    page.click("#applyExplore")
    expect(page.locator("section")).to_have_count(1)
    expect(page.locator("#location")).to_have_text("parser/parser.go:11")
    page.click("#crumb button >> nth=0")
    expect(page.locator("#crumb button")).to_have_count(1)
    page.click("#edit")
    page.wait_for_timeout(400)
    args = record.read_text().splitlines()
    assert args == [str((sample / "parser/parser.go").resolve()), "11", "1"]

    page.evaluate("""() => {
        const c = document.querySelectorAll('code');
        getSelection().setBaseAndExtent(c[0].querySelector("mark").firstChild,2,c[1].lastChild,5);
    }""")
    page.keyboard.press("Control+c")
    assert clipboard() == "nc Words(s string) []string {\n\n…\n\nfunc First"
    page.click("#md")
    assert "parser/parser.go:6" in clipboard() and "parser/parser.go:11" in clipboard()
    with page.expect_response("**/range") as response:
        page.click(".gap >> nth=1")
    assert response.value.json()["Start"] == 6
    expect(page.locator("code")).to_have_count(6)
    fill("grep", "[")
    expect(page.locator("#notice")).to_be_visible()
    fill("grep", "")
    expect(page.locator("#location")).to_have_text("parser/parser.go:11")
    page.select_option("#dirs", "docs")
    expect(page.locator("section")).to_have_count(0)
    fill("filter", ".md$")
    page.evaluate("""() => {
        const c = document.querySelectorAll('code');
        getSelection().setBaseAndExtent(c[1].firstChild,0,c[2].firstChild,91);
    }""")
    page.keyboard.press("Control+c")
    assert clipboard() == page.evaluate("document.querySelectorAll('code')[1].textContent+'\\n'+document.querySelectorAll('code')[2].textContent.slice(0,91)")
    page.click("#crumb button >> nth=0")
    expect(page.locator("#dirs option")).to_have_count(3)
    fill("filter", "!^.gitignore$")
    page.select_option("#sort", "size")
    expect(page.locator("#list button").first).to_have_text("example.html")
    page.click("#reverse")
    expect(page.locator("#list button").last).to_have_text("example.html")
    page.click("#settings")
    page.fill("#batch","2")
    page.click("#applyExplore")
    expect(page.locator("section")).to_have_count(2)
    page.click("#more")
    expect(page.locator("section")).to_have_count(4)
    expect(page.locator("#more")).to_be_hidden()
    page.locator("#list button").first.click()
    before = page.inner_text("#location")
    page.evaluate("document.querySelector('#view').scrollTop = document.querySelectorAll('section')[2].offsetTop")
    expect(page.locator("#list button").nth(2)).to_have_class("active")
    expect(page.locator("#location")).to_have_text(before)


def check_restoration(page, sample):
    """Restore pages by repeating the new query, and pin only explicit gap clicks."""
    folder = sample / "restore"
    folder.mkdir()
    original = "hit first\nprivate middle\nreplacement\ncontext\nhit last\n"
    for name in ["a.txt", "b.txt", "c.txt"]:
        (folder / name).write_text(original)
    page.reload()
    expect(page.locator("#settings")).to_be_enabled()

    def update(action):
        with page.expect_response("**/view"):
            action()
        expect(page.locator("#count")).to_contain_text("候補")

    def fill(name, value):
        update(lambda: page.fill("#" + name, value))

    def limits(files, rows):
        page.click("#settings")
        page.fill("#batch", str(files))
        page.fill("#rows", str(rows))
        update(lambda: page.click("#applyExplore"))

    def numbers(i):
        return page.locator("section").nth(i).locator(".line").evaluate_all(
            "els=>els.map(e=>+e.dataset.line)"
        )

    update(lambda: page.click("#refresh"))
    update(lambda: page.select_option("#dirs", "restore"))
    fill("both", "0")
    fill("grep", "^hit")
    limits(1, 30000)
    expect(page.locator("section")).to_have_count(1)
    update(lambda: page.click("#more"))
    expect(page.locator("section")).to_have_count(2)
    page.locator(".gap").nth(1).click()
    expect(page.locator("#collapse")).to_be_visible()
    assert numbers(1) == [1, 2, 3, 4, 5]
    page.locator("section").nth(1).locator('[data-line="3"]').click()
    fill("after", "1")
    assert numbers(0) == [1, 2, 5]
    assert numbers(1) == [1, 2, 3, 4, 5]
    expect(page.locator("#location")).to_have_text("restore/b.txt:3")
    fill("after", "0")
    fill("grep", "^hit|^replacement")
    assert numbers(0) == [1, 3, 5]
    assert numbers(1) == [1, 2, 3, 4, 5]
    expect(page.locator("mark")).to_have_count(6)
    expect(page.locator("#hits")).to_have_text("6 件")
    fill("filter", "nothing")
    expect(page.locator("section")).to_have_count(0)
    fill("filter", "")
    expect(page.locator("section")).to_have_count(2)
    assert numbers(1) == [1, 2, 3, 4, 5]
    update(lambda: page.click("#reverse"))
    expect(page.locator("#list button").first).to_have_text("c.txt")
    expect(page.locator("#location")).to_have_text("restore/b.txt:3")
    assert numbers(1) == [1, 2, 3, 4, 5]
    update(lambda: page.click("#refresh"))
    assert numbers(1) == [1, 2, 3, 4, 5]
    # Same byte length and same path, but a different revision.
    (folder / "b.txt").write_text(original.replace("private", "updated"))
    update(lambda: page.click("#refresh"))
    assert numbers(1) == [1, 3, 5]
    expect(page.locator("#collapse")).to_be_hidden()
    update(lambda: page.click("#more"))
    expect(page.locator("section")).to_have_count(3)
    expect(page.locator("#more")).to_be_hidden()
    fill("filter", "^b.txt$")
    fill("grep", "^hit")
    limits(1, 1)
    assert numbers(0) == [1]
    update(lambda: page.click("#more"))
    assert numbers(0) == [1, 5]
    update(lambda: page.click("#refresh"))
    assert numbers(0) == [1, 5]
    expect(page.locator("h2")).to_have_count(1)
    expect(page.locator("h2")).to_contain_text("2 件")
    page.click("#prev")
    fill("both","1")
    assert numbers(0) == [1, 2, 4, 5]
    expect(page.locator("#location")).to_have_text("restore/b.txt:5")
    expect(page.locator("#hits")).to_have_text("2/2")
    fill("both","0")
    expect(page.locator("#hits")).to_have_text("2/2")
    page.click(".gap")
    expect(page.locator("code")).to_have_count(5)
    expect(page.locator("code").nth(1)).to_have_text("updated middle")
    update(lambda: page.click("#collapse"))
    assert numbers(0) == [1, 5]
    expect(page.locator("#collapse")).to_be_hidden()
    update(lambda: page.click("#less"))
    assert numbers(0) == [1]
    expect(page.locator("#less")).to_be_hidden()
    expect(page.locator("#more")).to_be_visible()


def check_selection(page, sample):
    """A real backwards mouse drag across two files, including an empty line."""
    folder = sample / "clipboard"
    folder.mkdir()
    first = "left 🚀\n\n\t前半  "
    second = "後半 🐈 end"
    (folder / "a.txt").write_text(first)
    (folder / "b.txt").write_text(second)
    page.reload()
    page.click("#refresh")
    expect(page.locator('#dirs option[value="clipboard"]')).to_have_count(1)
    page.select_option("#dirs", "clipboard")
    expect(page.locator("code")).to_have_count(4)
    page.keyboard.press("Escape")

    # Locate exact character boundaries using UTF-16 offsets in the rendered text.
    def point(row, offset):
        return page.locator("code").nth(row).evaluate("""(el, offset) => {
            const r = document.createRange();
            r.setStart(el.firstChild, offset);
            r.collapse(true);
            const box = r.getBoundingClientRect();
            return [box.left, box.top+box.height/2];
        }""", offset)

    start = point(3, 5)
    end = point(0, 5)
    page.mouse.move(*start)
    page.mouse.down()
    page.mouse.move(*end, steps=12)
    page.mouse.up()
    page.keyboard.press("Control+c")
    assert page.evaluate("navigator.clipboard.readText()") == "🚀\n\n\t前半  \n\n…\n\n後半 🐈"
    page.click("#pos")
    assert page.evaluate("navigator.clipboard.readText()") == "clipboard/a.txt:1-3\nclipboard/b.txt:1"
    page.click("#md")
    markdown = page.evaluate("navigator.clipboard.readText()")
    assert markdown == ("### clipboard/a.txt:1-3\n\n```txt\n🚀\n\n\t前半  \n```\n\n"
                        "### clipboard/b.txt:1\n\n```txt\n後半 🐈\n```")


def check_long_file(page, sample):
    lines = [f"line {i}" for i in range(1, 1601)]
    lines[4] = "x" * 400
    (sample / "long.txt").write_text("\n".join(lines))
    page.reload()
    expect(page.locator("#settings")).to_be_enabled()
    with page.expect_response("**/view"):
        page.click("#refresh")
    page.fill("#filter", "^long.txt$")
    expect(page.locator("#list button")).to_have_count(1)
    expect(page.locator("code")).to_have_count(len(lines))
    page.keyboard.press("Escape")
    page.click("#wrap")
    assert page.evaluate("document.querySelector('#view').scrollWidth > document.querySelector('#view').clientWidth")
    page.click("#wrap")
    page.evaluate("""() => {
        const c = document.querySelectorAll('code');
        getSelection().setBaseAndExtent(c[126].firstChild,0,c[130].firstChild,8);
    }""")
    page.keyboard.press("Control+c")
    assert page.evaluate("navigator.clipboard.readText()") == "\n".join(lines[126:131])
    page.fill("#grep", "^line")
    expect(page.locator("mark")).to_have_count(1599)
    page.click("#prev")
    expect(page.locator("#location")).to_have_text("long.txt:1600")
    expect(page.locator("mark.active")).to_be_in_viewport()
    page.click("#raw")
    assert page.evaluate("navigator.clipboard.readText()") == "line 1600"


def check_interrupted_render(page, sample):
    (sample / "large.txt").write_text("body\n" * 11999 + "last line\n")
    page.fill("#filter", "^large.txt$")
    page.fill("#grep", "last line")
    page.click("#refresh")
    expect(page.locator("mark")).to_have_text(["last line"])
    # Pause the next long render. No partial result should reach the reader,
    # even if a new query finishes before the old render resumes.
    page.evaluate("""() => {
        window.seen = [];
        const view = document.querySelector('#view');
        new MutationObserver(() => seen.push(view.querySelectorAll('code').length))
          .observe(view, {childList:true});
        Object.defineProperty(window, 'scheduler', {configurable:true, value:{
          yield: () => new Promise(resolve => { window.resume = resolve; view.dataset.paused = "yes" })
        }});
    }""")
    page.fill("#grep", "")
    expect(page.locator("#view")).to_have_attribute("data-paused", "yes")
    expect(page.locator("mark")).to_have_text("last line")
    page.fill("#grep", "^last")
    expect(page.locator("mark")).to_have_text("last")
    page.evaluate("window.scheduler.yield = undefined; window.resume()")
    page.fill("#grep", "")
    expect(page.locator("code")).to_have_count(12000)
    assert page.evaluate("window.seen") == [3, 12000]
    expect(page.locator("code").last).to_have_text("last line")
    page.keyboard.press("Escape")
    page.keyboard.press("/")
    page.fill("#findText", "body")
    expect(page.locator("#findCount")).to_have_text("1/11999")
    page.keyboard.press("Shift+Enter")
    expect(page.locator("#findCount")).to_have_text("11999/11999")
    page.wait_for_function("""() => {
        const hits = CSS.highlights.get('page-matches');
        return hits.size < 11999 && [...hits].some(r =>
            r.startContainer.parentElement.closest('.line').dataset.line === '11999');
    }""")
    page.fill("#findText", "last line")
    expect(page.locator("code").last).to_be_in_viewport()
    page.keyboard.press("Escape")
    page.evaluate("delete window.scheduler")


def check_viewport(page, sample):
    """Cursor and first visible source line are distinct, even after reflow."""
    folder = sample / "reading"
    folder.mkdir()
    for filename in ("a.txt", "b.txt", "c.txt"):
        (folder / filename).write_text("".join(
            f"Marker {n} " + "long long " * 16 + "\n" if n % 3 == 0 else "body\n"
            for n in range(300)
        ))
    page.set_viewport_size({"width": 1100, "height": 760})
    page.reload()
    expect(page.locator("#settings")).to_be_enabled()

    def update(action):
        with page.expect_response("**/view"):
            action()
        expect(page.locator("#count")).to_contain_text("候補")

    update(lambda: page.click("#refresh"))
    update(lambda: page.select_option("#dirs", "reading"))
    update(lambda: page.fill("#grep", "^Marker"))
    update(lambda: page.fill("#both", "0"))
    page.click("#settings")
    page.fill("#batch", "1")
    update(lambda: page.click("#applyExplore"))
    update(lambda: page.click("#more"))
    page.locator(".gap").first.click()
    expect(page.locator("#collapse")).to_be_visible()
    page.evaluate("""() => {
        const row = document.querySelectorAll('section')[1].querySelector('[data-line="100"]');
        row.scrollIntoView({block:'start'});
        document.querySelector('#view').scrollTop -= 45;
    }""")

    def anchored():
        expect(page.locator("#list button.active")).to_have_text("b.txt")
        expect(page.locator("#location")).to_have_text("reading/a.txt:1")
        page.wait_for_function("""() => {
            const view = document.querySelector('#view');
            const rect = view.getBoundingClientRect();
            const scale = view.currentCSSZoom || 1;
            const row = document.elementFromPoint(rect.left+20*scale, rect.top+50*scale).closest('.line');
            return row?.dataset.line === '100' && row.closest('section').dataset.index === '1'
                && Math.abs((row.getBoundingClientRect().top - rect.top)/scale - 45) < 2;
        }""", timeout=3000)

    anchored()
    page.evaluate("document.body.style.zoom='1.25'")
    anchored()
    page.evaluate("document.body.style.zoom='1'")
    anchored()
    page.set_viewport_size({"width": 800, "height": 730})
    anchored()
    assert page.evaluate("document.documentElement.scrollWidth === innerWidth")
    width = page.locator("#view").evaluate("el => el.clientWidth")
    page.click("#toggle")
    expect(page.locator("#sidebar")).to_be_hidden()
    expect(page.locator("#toggle")).to_have_attribute("aria-expanded", "false")
    assert page.locator("#view").evaluate("el => el.clientWidth") > width
    anchored()
    page.click("#wrap")
    anchored()
    update(lambda: page.fill("#before", "1"))
    anchored()
    expect(page.locator("#sidebar")).to_be_hidden()
    page.click("#wrap")
    page.keyboard.press("b")
    expect(page.locator("#toggle")).to_have_attribute("aria-expanded", "true")
    expect(page.locator("#list button.active")).to_be_in_viewport()
    anchored()
    page.locator("aside").evaluate("el=>el.style.width='325px'")
    anchored()
    page.locator("#list button.active").focus()
    page.keyboard.press("b")
    expect(page.locator("#view")).to_be_focused()
    page.keyboard.press("b")
    expect(page.locator("#sidebar")).to_have_css("width", "325px")
    anchored()
    page.keyboard.press("z")
    for selector in ["header", "#sidebar", "#paging", "footer"]:
        expect(page.locator(selector)).to_be_hidden()
    assert page.locator("#view").bounding_box() == dict(x=0, y=0, width=800, height=730)
    anchored()
    page.keyboard.press("z")
    expect(page.locator("#sidebar")).to_have_css("width", "325px")
    expect(page.locator("footer")).to_be_visible()
    expect(page.locator("#more")).to_be_visible()
    anchored()
    page.keyboard.press("b")
    page.keyboard.press("z")
    page.keyboard.press("Escape")
    expect(page.locator("#sidebar")).to_be_hidden()
    expect(page.locator("header")).to_be_visible()
    anchored()
    page.keyboard.press("z")
    page.keyboard.press("b")
    expect(page.locator("#sidebar")).to_be_visible()
    for key, field in [("g", "#grep"), ("f", "#filter")]:
        page.keyboard.press("z")
        page.keyboard.press(key)
        expect(page.locator(field)).to_be_focused()
        page.keyboard.press("Escape")
    page.focus("#filter")
    page.keyboard.type("bz")
    expect(page.locator("#filter")).to_have_value("bz")
    expect(page.locator("#sidebar")).to_be_visible()


def check_folds(page):
    page.reload()
    expect(page.locator("section").first).to_be_visible()
    page.fill("#filter", "^parser/ .go$")
    expect(page.locator("section")).to_have_count(2)
    source = page.locator('section:has(h2[title="parser/parser.go"])')
    control = source.locator(".fold")
    source.locator('[data-line="11"]').click()
    source.locator("h2").click()
    expect(control).to_have_attribute("aria-expanded", "false")
    expect(source.locator("code").first).to_be_hidden()
    expect(page.locator("#edit")).to_be_disabled()
    control.press("Enter")
    expect(page.locator("#location")).to_have_text("parser/parser.go:11")
    control.click()
    page.fill("#grep", "^func ")
    expect(page.locator("mark")).to_have_count(3)
    expect(page.locator("#hits")).to_have_text("1 件")
    expect(source.locator("h2")).to_contain_text("2 件")
    page.click("#next")
    expect(page.locator("#location")).to_contain_text("parser_test.go:")
    page.select_option("#bulk", "md")
    text = page.evaluate("navigator.clipboard.readText()")
    assert "parser_test.go" in text and "parser/parser.go" not in text
    page.fill("#filter", "_test.go$")
    expect(control).to_have_count(0)
    page.fill("#filter", "^parser/ .go$")
    expect(control).to_have_attribute("aria-expanded", "false")
    page.click("#reverse")
    expect(page.locator("#list button").last).to_have_text("parser/parser.go")
    page.fill("#both", "0")
    expect(page.locator("code")).to_have_count(3)
    page.select_option("#dirs", "parser")
    expect(page.locator("#crumb")).to_contain_text("parser")
    page.fill("#filter", ".go$")
    expect(control).to_have_attribute("aria-expanded", "false")
    page.click("#wrap")
    with page.expect_response("**/view"):
        page.click("#refresh")
    expect(source.locator("mark").first).to_be_hidden()
    control.click()
    expect(source.locator("mark").first).to_be_visible()
    expect(page.locator("#hits")).to_have_text("3 件")


def check_markdown_html(page, sample):
    shutil.copyfile("docs/sample.png", sample / "docs/sample.png")
    (sample / "docs/linked.md").write_text(
        "# リンク先\n\n" + "前の本文\n\n" * 30 + "## 対象\n\n本文\n"
    )
    with (sample / "docs/読み方 メモ.md").open("a") as f:
        f.write("\n\n## 表と画像\n\n![sample](sample.png)\n\n[リンク](linked.md#対象)\n\n"
                "**太字**を含む段落\n\n"
                "| 名前 | 値 |\n| --- | --- |\n| a | 1 |\n")
    page.reload()
    expect(page.locator("#settings")).to_be_enabled()

    def update(action):
        with page.expect_response("**/view"):
            action()
        expect(page.locator("#count")).to_contain_text("候補")

    update(lambda: page.click("#refresh"))
    update(lambda: page.fill("#filter", ".md$"))
    update(lambda: page.click("#html"))
    expect(page.locator("#html")).to_have_attribute("aria-pressed", "true")
    expect(page.locator(".rendered-markdown")).to_have_count(2)
    source = page.locator('section:has(h2[title="docs/読み方 メモ.md"])')
    expect(source.locator("h1")).to_contain_text("文書の読み方")
    expect(source.locator("table")).to_contain_text("名前")
    expect(source.locator('img[src^="/assets/"]')).to_be_visible()
    strong = source.locator("strong", has_text="太字")
    expect(strong).to_have_css("display", "inline")
    expect(strong).to_have_css("font-size", "15px")
    expect(source.locator(".line")).to_have_count(0)
    source.locator("h1").click()
    expect(page.locator("#location")).to_have_text("docs/読み方 メモ.md")
    source.locator('a:has-text("リンク")').click()
    expect(page.locator("#list button.active")).to_contain_text("linked.md")
    expect(page.locator("#location")).to_have_text("docs/linked.md")
    expect(
        page.locator('section:has(h2[title="docs/linked.md"]) .rendered-markdown h2')
    ).to_be_in_viewport()
    expect(page.locator("#edit")).to_be_enabled()
    page.select_option("#bulk", "raw")
    page.wait_for_function(
        "async () => { const t = await navigator.clipboard.readText(); "
        + "return t.includes('# 文書の読み方') && t.includes('# リンク先') }"
    )
    for name in ["pos", "md", "raw"]:
        expect(page.locator("#" + name)).to_be_disabled()
    update(lambda: page.fill("#grep", "文書"))
    expect(page.locator("#html")).to_be_disabled()
    expect(page.locator(".rendered-markdown")).to_have_count(0)
    expect(page.locator(".line").first).to_be_visible()
    update(lambda: page.fill("#grep", ""))
    expect(page.locator("#html")).to_be_enabled()
    expect(page.locator(".rendered-markdown")).to_have_count(2)
    update(lambda: page.click("#html"))
    expect(page.locator(".rendered-markdown")).to_have_count(0)
    expect(page.locator(".line").first).to_be_visible()


def check_binary(page, sample):
    media = sample / "media"
    media.mkdir()
    (media / "a.png").write_bytes(b"\x89PNG\r\n\x1a\n")
    with (media / "b.mp4").open("wb") as f:
        f.truncate(1 << 30)
    (media / "c.txt").write_text("hello")
    page.reload()
    expect(page.locator("section").first).to_be_visible()
    with page.expect_response("**/view"):
        page.click("#refresh")
    page.fill("#filter", "^media/")
    expect(page.locator("section")).to_have_count(3)
    expect(page.locator(".binary h2 span")).to_have_text(["8 B", "1 GiB"])
    expect(page.locator("#list button span")).to_have_text(["8 B", "1 GiB"])
    expect(page.locator("article img, article video, .binary code, .binary .gap")).to_have_count(0)
    page.locator(".binary h2").last.click()
    expect(page.locator("#location")).to_have_text("media/b.mp4")
    for name in ["pos", "edit", "md", "raw"]:
        expect(page.locator("#" + name)).to_be_disabled()
    page.click("#path")
    assert page.evaluate("navigator.clipboard.readText()") == "media/b.mp4"
    page.select_option("#bulk", "raw")
    assert page.evaluate("navigator.clipboard.readText()") == "hello"
    page.click("#forward")
    expect(page.locator("#location")).to_have_text("media/c.txt:1")
    expect(page.locator("#edit")).to_be_enabled()
    page.fill("#grep", "hello")
    expect(page.locator("section")).to_have_count(1)
    expect(page.locator("mark")).to_have_text("hello")


def check_previews(page, sample):
    album = sample / "album"
    album.mkdir()
    for i in range(15):
        shutil.copyfile("docs/sample.png", album / f"{i:02}.png")
    (album / "bad.png").write_bytes(b"\x89PNG\r\n\x1a\n")
    (album / "video.mp4").write_bytes(b"\x00video")
    requests = []
    page.on("request", lambda req: requests.append(req.post_data_json["Path"])
            if req.url.endswith("/thumbnail") else None)
    page.reload()
    expect(page.locator("section").first).to_be_visible()
    with page.expect_response("**/view"):
        page.click("#refresh")
    page.fill("#filter", "^album/")
    expect(page.locator(".binary")).to_have_count(17)
    assert not requests
    page.click("#images")
    expect(page.locator(".preview")).to_have_count(16)
    first = page.locator(".preview").first.locator("canvas")
    expect(first).to_be_visible()
    assert first.evaluate("el => el.width <= 960 && el.height <= 600 && el.getBoundingClientRect().height > 0")
    page.locator("section .fold").first.click()
    expect(first).to_have_count(0)
    page.click("#images")
    page.click("#images")
    expect(page.locator("section.folded canvas")).to_have_count(0)
    page.locator("section .fold").first.click()
    expect(first).to_be_visible()
    assert "album/14.png" not in requests
    page.locator("#list button").nth(14).click()
    expect(page.locator(".preview").nth(14).locator("canvas")).to_be_visible()
    expect(first).to_have_count(0)
    expect(page.locator(".preview").last).to_contain_text("形式")
    assert "album/video.mp4" not in requests
    page.fill("#filter", "^album/00")
    expect(page.locator(".preview")).to_have_count(1)
    expect(first).to_be_visible()
    page.click("#images")
    expect(page.locator(".preview, canvas")).to_have_count(0)
    expect(page.locator(".binary")).to_have_count(1)


def check_git(page, sample):
    page.reload()
    expect(page.locator("section").first).to_be_visible()
    page.select_option("#git", "changes")
    expect(page.locator("#notice")).to_contain_text("全ファイル")
    page.select_option("#git", "")
    expect(page.locator("#count")).to_contain_text("表示")
    subprocess.run(["git", "init", "-q"], cwd=sample, check=True)
    target = sample / "review.txt"
    target.write_text("index only\n")
    subprocess.run(["git", "add", "review.txt"], cwd=sample, check=True)
    target.write_text("worktree only\n")
    page.select_option("#git", "staged")
    expect(page.locator("section")).to_have_count(1)
    expect(page.locator("h2")).to_contain_text("ステージ済み＋未ステージ")
    expect(page.locator("code")).to_have_text("worktree only")
    page.fill("#filter", "^review")
    page.select_option("#git", "untracked")
    expect(page.locator("section")).to_have_count(0)
    (sample / "review-new.txt").write_text("untracked text\n")
    page.click("#refresh")
    expect(page.locator("h2")).to_contain_text("未追跡")
    page.select_option("#git", "changes")
    expect(page.locator("section")).to_have_count(2)
    page.fill("#grep", "worktree")
    expect(page.locator("mark")).to_have_text("worktree")
    page.select_option("#git", "unstaged")
    expect(page.locator("#count")).to_contain_text("1 候補")


with tempfile.TemporaryDirectory() as tmp, sync_playwright() as pw:
    binary = pathlib.Path(tmp) / "folio"
    record = pathlib.Path(tmp) / "args"
    subprocess.run(["go", "build", "-o", binary, "."], check=True)
    recorder = "import sys;print(*sys.argv[2:],sep='\\n',file=open(sys.argv[1],'w'))"
    edit = [sys.executable, "-c", recorder, str(record), "{path}", "{line}", "{column}"]
    sample = shutil.copytree("testdata/sample", pathlib.Path(tmp) / "sample")
    (sample / ".gitignore").write_text("ignored.go\n")
    for name in ["ignored.go", "cache/a.go", "node_modules/b.go"]:
        f = sample / "parser" / name
        f.parent.mkdir(exist_ok=True)
        f.write_text("func Extra() {}\n")
    server = subprocess.Popen(
        [binary, "--no-browser", "--edit", json.dumps(edit), "--exclude-dir", "cache", sample],
        env={**os.environ, "XDG_CACHE_HOME": str(pathlib.Path(tmp) / "cache")},
        stderr=subprocess.PIPE, text=True,
    )
    try:
        url = server.stderr.readline().strip()
        browser = pw.chromium.launch(executable_path=shutil.which("chromium"))
        page = browser.new_page(permissions=["clipboard-read", "clipboard-write"],
                                viewport={"width": 1160, "height": 760})
        errors = []
        page.on("pageerror", lambda err: errors.append(err))
        page.goto(url)
        check(page, record, sample)
        check_restoration(page, sample)
        check_selection(page, sample)
        check_long_file(page, sample)
        check_interrupted_render(page, sample)
        check_viewport(page, sample)
        check_folds(page)
        check_markdown_html(page, sample)
        check_binary(page, sample)
        check_previews(page, sample)
        if shutil.which("git"):
            check_git(page, sample)
        assert not errors, errors
        browser.close()
        print("browser smoke test passed")
    finally:
        server.terminate()
        server.wait()
