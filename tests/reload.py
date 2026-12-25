"""Exercise live reload with two Chromium tabs and a real external HTTP client."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
from urllib.request import Request, urlopen

from playwright.sync_api import expect, sync_playwright


def check(browser, root, url):
    def notify(cwd, *paths):
        payload = json.dumps({"cwd": str(cwd), "paths": paths}).encode()
        request = Request(url+"reload", payload, {"Authorization": "Bearer test-secret"})
        with urlopen(request, timeout=5) as response:
            assert response.status == 202 and not response.read()

    errors = []
    a, b = browser.new_page(), browser.new_page()
    for tab in [a, b]:
        tab.on("pageerror", lambda e: errors.append(e))
        tab.goto(url)
        expect(tab.locator("#watch")).to_have_attribute("data-ready", "true")
    b.fill("#filter", "^other/")
    expect(b.locator("section")).to_have_count(1)
    expect(b.locator("#watch")).to_have_attribute("data-ready", "true")
    docs = root / "docs"
    first = docs / "a.md"
    second = docs / "b.md"
    other = root / "other/a.md"
    first.write_text("new A")
    second.write_text("new B")
    other.write_text("new other")
    a.click("#reload")
    a.locator("#reloadList input").nth(1).check()
    a.click("#applyReload")
    expect(a.locator("code")).to_have_text(["new A", "new B", "old other"])
    first.write_text("pushed A")
    second.write_text("pushed B")
    notify(docs, "a.md", "a.md", "b.md", "../other/a.md", "/tmp/file")
    expect(a.locator("code")).to_have_text(["pushed A", "pushed B", "old other"])
    expect(b.locator("code")).to_have_text("old other")
    notify("other", "a.md")
    expect(b.locator("code")).to_have_text("new other")
    expect(a.locator("code")).to_have_text(["pushed A", "pushed B", "new other"])
    a.fill("#filter", "^docs/")
    expect(a.locator("section")).to_have_count(2)
    a.select_option("#watch", "md")
    expect(a.locator("#watch")).to_have_attribute("data-ready", "true")
    tmp = docs / ".tmp"
    tmp.write_text("atomic")
    tmp.replace(first)
    expect(a.locator("code").first).to_have_text("atomic")
    first.unlink()
    expect(a.locator("code")).to_have_text(["pushed B"])
    first.write_text("recreated")
    expect(a.locator("code")).to_have_text(["recreated", "pushed B"])
    a.fill("#grep", "match")
    expect(a.locator("code")).to_have_count(0)
    for i in range(15):
        second.write_text(f"match {i}")
    expect(a.locator("code")).to_have_text("match 14")
    a.select_option("#watch", "")
    expect(a.locator("#watch")).to_have_attribute("data-ready", "true")
    second.write_text("match stopped")
    first.write_text("match explicit")
    notify("docs", "a.md")
    expect(a.locator("code")).to_have_text(["match explicit", "match 14"])
    # Repeat the reload with one file per page. A new hit in the first file
    # must not discard the existing second page or read its modified body.
    a.click("#settings")
    a.fill("#batch", "1")
    a.click("#applyExplore")
    expect(a.locator("section")).to_have_count(1)
    a.click("#more")
    expect(a.locator("section")).to_have_count(2)
    second.write_text("match silent")
    first.write_text("match page one")
    notify("docs", "a.md")
    expect(a.locator("code")).to_have_text(["match page one", "match stopped"])
    expect(a.locator("#more")).to_be_hidden()

    # The first stream ends right after ready. A write during the gap must be
    # recovered by the reconnect refresh even without an explicit notification.
    c = browser.new_page()
    c.on("pageerror", lambda e: errors.append(e))

    def disconnect(route):
        other.write_text("updated while disconnected")
        route.fulfill(status=200, content_type="application/x-ndjson", body='{"ready":true}\n')

    c.route("**/events", disconnect, times=1)
    c.goto(url)
    expect(c.locator("code").last).to_have_text("updated while disconnected")
    assert not errors, errors


with tempfile.TemporaryDirectory() as tmp, sync_playwright() as pw:
    binary = Path(tmp) / "folio"
    subprocess.run(["go", "build", "-o", binary, "."], check=True)
    root = Path(tmp) / "sample"
    for path, value in [("docs/a.md", "A"), ("docs/b.md", "B"), ("other/a.md", "other")]:
        f = root / path
        f.parent.mkdir(exist_ok=True, parents=True)
        f.write_text("old "+value)
    server = subprocess.Popen([binary, "--no-browser", root], stderr=subprocess.PIPE,
                              text=True, env={**os.environ, "FOLIO_RELOAD_TOKEN": "test-secret"})
    try:
        browser = pw.chromium.launch(executable_path=shutil.which("chromium"))
        check(browser, root, server.stderr.readline().strip())
        browser.close()
        print("live reload passed")
    finally:
        server.terminate()
        server.wait()
