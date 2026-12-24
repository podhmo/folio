"""Measure a warm context change with the real UI, excluding input debounce."""
import pathlib
import shutil
import statistics
import subprocess
import tempfile

from playwright.sync_api import sync_playwright


def trial(page, after):
    # Read scrollHeight to include synchronous layout. Paint is not measured.
    return page.evaluate("""async after => {
        const view = document.querySelector('#view');
        const input = document.querySelector('#after');
        performance.clearResourceTimings();
        const done = new Promise(resolve => {
          const observer = new MutationObserver(() => {
            observer.disconnect();
            const height = view.scrollHeight;
            const end = performance.now();
            const resource = performance.getEntriesByName(location.origin+'/view').at(-1);
            resolve([resource.responseEnd-resource.startTime,end-resource.responseEnd,
                     resource.decodedBodySize,view.querySelectorAll('code').length]);
          });
          observer.observe(view,{childList:true});
        });
        input.value = after;
        input.dispatchEvent(new Event('input'));
        return done;
    }""", after)


def measure(browser, binary, folder, count):
    folder.mkdir()
    block = "func X\n" + "// text\n" * 99
    for i in range(count):
        (folder / f"{i:04}.go").write_text(f"{i:04}\n" + block * (1000 // count))
    server = subprocess.Popen([binary, "--no-browser", folder], stderr=subprocess.PIPE, text=True)
    page = browser.new_page(viewport={"width": 1280, "height": 720})
    try:
        page.goto(server.stderr.readline().strip())
        page.wait_for_selector("section")
        page.fill("#before", "1")
        page.fill("#grep", "^func ")
        page.wait_for_selector("mark")
        samples = []
        for _ in range(5):
            trial(page, 2)
            sample = trial(page, 1)
            assert sample[3] == 3000
            samples.append(sample)
        print(count, "files, median [HTTP ms, JSON + DOM + layout ms, bytes, lines]",
              [round(statistics.median(x), 2) for x in zip(*samples)])
    finally:
        page.close()
        server.terminate()
        server.wait()


with tempfile.TemporaryDirectory() as tmp, sync_playwright() as pw:
    binary = pathlib.Path(tmp) / "folio"
    subprocess.run(["go", "build", "-o", binary, "."], check=True)
    browser = pw.chromium.launch(executable_path=shutil.which("chromium"))
    for n in [1, 200]:
        measure(browser, binary, pathlib.Path(tmp) / str(n), n)
    browser.close()
