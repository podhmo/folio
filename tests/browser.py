"""Optional smoke test. Run from repository root with Python Playwright and Chromium."""
import json
import pathlib
import shutil
import subprocess
import sys
import tempfile

from playwright.sync_api import expect, sync_playwright


def check(page, record):
    def fill(name, value):
        with page.expect_response("**/view"):
            page.fill("#" + name, value)
        page.wait_for_function("document.querySelector('#count').textContent !== '読込中…'")

    def clipboard():
        return page.evaluate("navigator.clipboard.readText()")

    expect(page.locator("section")).to_have_count(4)
    page.click("#forward")
    expect(page.locator("#location")).to_have_text("example.html:1")
    page.keyboard.press("J")
    expect(page.locator("#location")).to_have_text("parser/parser.go:1")
    fill("filter", ".go$ !_test.go$")
    fill("both", "0")
    fill("grep", "^func ")
    expect(page.locator("mark")).to_have_count(2)
    page.click("#next")
    page.click("#next")
    expect(page.locator("#location")).to_have_text("parser/parser.go:11")
    page.click("#edit")
    page.wait_for_timeout(400)
    args = record.read_text().splitlines()
    assert args == [str(pathlib.Path("testdata/sample/parser/parser.go").resolve()), "11", "1"]

    page.evaluate("""() => {
        const c = document.querySelectorAll("code");
        getSelection().setBaseAndExtent(c[0].querySelector("mark").firstChild,2,c[1].lastChild,5);
    }""")
    page.keyboard.press("Control+c")
    assert clipboard() == "nc Words(s string) []string {\n\n…\n\nfunc First"
    page.click("#md")
    assert "parser/parser.go:6" in clipboard() and "parser/parser.go:11" in clipboard()
    page.click(".gap >> nth=1")
    expect(page.locator("code")).to_have_count(6)
    fill("grep", "[")
    expect(page.locator("#notice")).to_be_visible()
    fill("grep", "")
    expect(page.locator("#location")).to_have_text("parser/parser.go:11")
    page.select_option("#dirs", "docs")
    expect(page.locator("section")).to_have_count(0)
    fill("filter", ".md$")
    page.evaluate("""() => {
        const c = document.querySelectorAll("code");
        getSelection().setBaseAndExtent(c[1].firstChild,0,c[2].firstChild,91);
    }""")
    page.keyboard.press("Control+c")
    assert clipboard() == page.evaluate("docs[0].Lines[1]+'\\n'+docs[0].Lines[2].slice(0,91)")
    page.click("#crumb button >> nth=0")
    expect(page.locator("#dirs option")).to_have_count(3)
    fill("filter", "")
    page.select_option("#sort", "size")
    expect(page.locator("#list button").first).to_have_text("example.html")
    page.click("#reverse")
    expect(page.locator("#list button").last).to_have_text("example.html")


with tempfile.TemporaryDirectory() as tmp, sync_playwright() as pw:
    binary = pathlib.Path(tmp) / "folio"
    record = pathlib.Path(tmp) / "args"
    subprocess.run(["go", "build", "-o", binary, "."], check=True)
    recorder = "import sys;print(*sys.argv[2:],sep='\\n',file=open(sys.argv[1],'w'))"
    edit = [sys.executable, "-c", recorder, str(record), "{path}", "{line}", "{column}"]
    server = subprocess.Popen(
        [binary, "--no-browser", "--edit", json.dumps(edit), "testdata/sample"],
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
        check(page, record)
        assert not errors, errors
        browser.close()
        print("browser smoke test passed")
    finally:
        server.terminate()
        server.wait()
