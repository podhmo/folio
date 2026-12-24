"""Optional smoke test. Run from repository root with Python Playwright and Chromium."""
import json
import pathlib
import shutil
import subprocess
import sys
import tempfile

from playwright.sync_api import expect, sync_playwright


def check(page, record, sample):
    def fill(name, value):
        with page.expect_response("**/view"):
            page.fill("#" + name, value)
        page.wait_for_function("document.querySelector('#count').textContent !== '読込中…'")

    def clipboard():
        return page.evaluate("navigator.clipboard.readText()")

    expect(page.locator("section")).to_have_count(5)
    page.click("#forward")
    page.click("#forward")
    expect(page.locator("#location")).to_have_text("example.html:1")
    page.keyboard.press("J")
    expect(page.locator("#location")).to_have_text("parser/parser.go:1")
    fill("filter", ".go$ !_test.go$")
    fill("both", "0")
    fill("grep", "^func ")
    expect(page.locator("mark")).to_have_count(2)
    # Split a single grep result at a file-relative line boundary.
    page.click("#settings")
    page.fill("#rows", "1")
    page.click("#applyExplore")
    expect(page.locator("code")).to_have_count(1)
    expect(page.locator("#notice")).to_contain_text("読込途中 1")
    expect(page.locator(".gap")).to_have_count(1)
    page.click("#more")
    expect(page.locator("#more")).to_be_hidden()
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
        assert not errors, errors
        browser.close()
        print("browser smoke test passed")
    finally:
        server.terminate()
        server.wait()
