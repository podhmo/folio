"""Exercise live reload with two Chromium tabs and a real external HTTP client."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
from urllib.error import HTTPError
from urllib.parse import urlsplit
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
    control = a.locator('h2 .fold[aria-label$="b.md"]')
    control.focus()
    first.write_text("a")
    expect(a.locator("code")).to_have_text(["a", "pushed B"])
    expect(control).to_be_focused()
    a.select_option("#sort", "size")
    expect(a.locator("#sortStatus")).to_have_text("サイズの昇順、2 ファイル")
    entry = a.locator('#list button[title="docs/b.md"]')
    entry.focus()
    first.write_text("a much larger file")
    expect(a.locator("code")).to_have_text(["pushed B", "a much larger file"])
    expect(entry).to_be_focused()
    a.keyboard.press("Enter")
    expect(a.locator("#location")).to_have_text("docs/b.md:1")
    expect(a.locator('#list [aria-current="location"]')).to_have_text("docs/b.md")
    a.select_option("#sort", "path")
    expect(a.locator("code")).to_have_text(["a much larger file", "pushed B"])
    a.locator("h2 .fold").first.click()
    tmp = docs / ".tmp"
    tmp.write_text("atomic")
    tmp.replace(first)
    expect(a.locator("code").first).to_have_text("atomic")
    expect(a.locator("code").first).to_be_hidden()
    a.locator("h2 .fold").first.click()
    expect(a.locator("code").first).to_be_visible()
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
    for tab in [a, b, c]:
        tab.close()

    # The API must discover files even when no filesystem watcher is running.
    tab = browser.new_page()
    tab.on("pageerror", lambda e: errors.append(e))
    tab.goto(url)
    expect(tab.locator("#watch")).to_have_attribute("data-ready", "true")
    tab.fill("#filter", "^reports/ .md$")
    expect(tab.locator("section")).to_have_count(0)
    expect(tab.locator("#watch")).to_have_attribute("data-ready", "true")
    reports = root / "reports"
    reports.mkdir()
    (reports / ".ignore").write_text("ignored.md\n")
    api = reports / "api.md"
    api.write_text("found by API")
    notify("reports", "api.md", "api.md", "missing.md")
    expect(tab.locator("code")).to_have_text(["found by API"])
    api.write_text("second API request")
    notify(reports, "api.md")
    expect(tab.locator("code")).to_have_text(["second API request"])

    # Exercise the repository skill through the discovery symlink, with watch off.
    script = Path.cwd() / ".agents/skills/folio-reload/scripts/notify.py"

    def skill(*paths):
        subprocess.run(
            [sys.executable, "-I", script, "--cwd", reports, "--", *paths],
            cwd=root, check=True,
            env={**os.environ, "FOLIO_PORT": str(urlsplit(url).port),
                 "FOLIO_RELOAD_TOKEN": "test-secret"},
        )

    note = reports / "読み方 メモ.md"
    note.write_text("created by agent")
    api.write_text("also edited")
    skill(note.name, api.name, note.name)
    expect(tab.locator("code")).to_have_text(["also edited", "created by agent"])
    renamed = reports / "-renamed.md"
    note.rename(renamed)
    skill(note.name, renamed.name)
    expect(tab.locator("code")).to_have_text(["created by agent", "also edited"])
    renamed.unlink()
    api.write_text("second API request")
    skill(renamed.name, api.name)
    expect(tab.locator("code")).to_have_text(["second API request"])

    # Watch an initially empty folder and a folder that does not exist yet.
    empty = reports / "empty"
    empty.mkdir()
    if shutil.which("git"):
        subprocess.run(["git", "init", "-q"], cwd=root, check=True)
        tab.select_option("#git", "untracked")
        expect(tab.locator("h2")).to_contain_text("未追跡")
    tab.fill("#grep", "found")
    expect(tab.locator("section")).to_have_count(0)
    tab.select_option("#watch", "md")
    expect(tab.locator("#watch")).to_have_attribute("data-ready", "true")
    (empty / "note.md").write_text("found empty")
    expect(tab.locator("code")).to_have_text(["found empty"])
    nested = reports / "new" / "deep"
    nested.mkdir(parents=True)
    draft = nested / "draft.tmp"
    draft.write_text("found nested")
    new = nested / "next.md"
    draft.replace(new)
    expect(tab.locator("code")).to_have_text(["found empty", "found nested"])
    new.write_text("found edited")
    expect(tab.locator("code")).to_have_text(["found empty", "found edited"])
    new.rename(reports / "a.md")
    expect(tab.locator("code")).to_have_text(["found edited", "found empty"])
    (reports / "noise.txt").write_text("found ignored")
    (reports / "ignored.md").write_text("found ignored")
    (reports / "node_modules").mkdir()
    (reports / "node_modules/excluded.md").write_text("found ignored")
    (reports / "z.md").write_text("found final")
    expect(tab.locator("code")).to_have_text(["found edited", "found empty", "found final"])
    assert not errors, errors


def check_agent(browser, binary, root):
    # No port, token or common working directory shared between processes.
    script = Path.cwd() / ".agents/skills/folio-reload/scripts/notify.py"
    env = {k: v for k, v in os.environ.items() if not k.startswith("FOLIO_")}
    docs = root / "docs"
    docs.mkdir(parents=True)
    other = root.with_name("sibling")
    other.mkdir()
    note = docs / "読み方 メモ.md"
    note.write_text("before")
    cmd = [binary, "--agent", "--no-browser", root]

    def notify(folder):
        return subprocess.run([sys.executable, "-I", script, "--", note.name],
                              cwd=folder, env=env, capture_output=True, timeout=10)

    def start():
        return subprocess.Popen(cmd, env=env, stderr=subprocess.PIPE, text=True)

    server = start()
    try:
        url = server.stderr.readline().strip()
        assert url.startswith("http://127.0.0.1:"), url
        duplicate = subprocess.run(cmd, env=env, capture_output=True, timeout=5)
        assert duplicate.returncode and b"already running" in duplicate.stderr
        assert notify(other).returncode != 0
        try:
            urlopen(Request(url + "reload", b'{"paths":["docs/a.md"]}'), timeout=5)
            raise AssertionError("HTTP reload must still require a token")
        except HTTPError as e:
            assert e.code == 403
        tab = browser.new_page()
        tab.goto(url)
        expect(tab.locator("#watch")).to_have_attribute("data-ready", "true")
        expect(tab.locator("code")).to_have_text("before")
        note.write_text("from another shell")
        assert notify(docs).returncode == 0
        expect(tab.locator("code")).to_have_text("from another shell")
        # A closer root takes precedence without disturbing the parent's tab.
        nested = subprocess.Popen([*cmd[:-1], docs], env=env, stderr=subprocess.PIPE, text=True)
        try:
            inner = browser.new_page()
            inner.goto(nested.stderr.readline().strip())
            expect(inner.locator("#watch")).to_have_attribute("data-ready", "true")
            note.write_text("nested root only")
            assert notify(docs).returncode == 0
            expect(inner.locator("code")).to_have_text("nested root only")
            expect(tab.locator("code")).to_have_text("from another shell")
            inner.close()
        finally:
            nested.terminate()
            nested.wait(timeout=5)
        assert notify(docs).returncode == 0
        expect(tab.locator("code")).to_have_text("nested root only")
        tab.close()

        # A crash leaves a stale socket. A restart must be able to replace it.
        server.kill()
        server.wait(timeout=5)
        server = start()
        assert server.stderr.readline().startswith("http://127.0.0.1:")
        assert notify(docs).returncode == 0
    finally:
        server.terminate()
        server.wait(timeout=5)
    assert notify(docs).returncode != 0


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
        if sys.platform in ("linux", "darwin"):
            check_agent(browser, binary, Path(tmp) / "agent root")
        browser.close()
        print("live reload passed")
    finally:
        server.terminate()
        server.wait()
