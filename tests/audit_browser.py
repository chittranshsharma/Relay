import os

from playwright.sync_api import sync_playwright

PORT = int(os.getenv("RELAY_HTTP_PORT", "8080"))


def verify(engine):
    b = engine.launch()
    page = b.new_page(viewport={"width": 1360, "height": 820})
    page.set_default_timeout(3500)
    errors = []
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.goto(f"http://127.0.0.1:{PORT}/")
    page.evaluate("document.fonts.ready")

    def widths():
        for w in [320, 390, 768, 1024, 1360]:
            page.set_viewport_size({"width": w, "height": 820})
            width = page.evaluate("document.documentElement.scrollWidth")
            assert width <= w, (engine.name, w, width, page.url)

    widths()
    page.click('a[href="/audit#sample"]')
    page.wait_for_selector("#summary")
    page.evaluate("document.fonts.ready")
    assert page.inner_text("#summary") == "4 of 6 flagged for review"
    widths()
    page.click("[data-filter=missing]")
    assert page.locator("tbody tr").count() == 1
    page.click("#reset")
    widths()
    page.wait_for_load_state("networkidle")
    requests = []
    page.on("request", lambda r: requests.append(r.url))
    # WebKit's Playwright offline mode also rejects File API reads on Windows.
    if engine.name == "webkit":
        page.route("**/*", lambda route: route.abort())
    else:
        page.context.set_offline(True)

    def choose(i, content, enc="utf-8"):
        page.locator("input[type=file]").nth(i).set_input_files(
            {
                "name": "example.csv",
                "mimeType": "text/csv",
                "buffer": content.encode(enc),
            }
        )

    choose(0, "email,email\nx,x")
    page.wait_for_selector("#error:not(:empty)")
    assert "unique" in page.inner_text("#error")
    choose(
        0,
        "Mail\t<img src=x>\tcreated_time\n"
        + "private@example.org\t=SECRET\t2026-01-01T00:00Z\n" * 21
        + "other@example.org\tdata\t2026-01-01T00:00Z",
        "utf-16",
    )
    choose(
        1,
        "contact_id,email,owner,created_at\n0001,private@example.org,,2026-01-01T00:25Z",
    )
    choose(2, "contact_id\n0002")
    page.wait_for_selector(".source:last-child select")
    page.click("#run")
    assert "same identifier" in page.inner_text("#error")
    page.locator(".source:first-child select").nth(1).select_option("0")
    widths()
    page.click("#run")
    assert "22 of 22" in page.inner_text("#summary")
    assert page.locator("tbody tr").count() == 20
    page.click("#next")
    assert page.locator("tbody tr").count() == 2
    page.click("[data-filter=missing]")
    assert page.locator("tbody tr").count() == 1
    with page.expect_download() as dl:
        page.click("#download")
    contents = dl.value.path().read_text()
    assert (
        len(contents.splitlines()) == 23
        and "private" not in contents
        and "SECRET" not in contents
        and "Slow creation" in contents
        and "No opportunity" in contents
    )
    page.click("#edit")
    page.fill("#minutes", "30")
    page.click("#run")
    assert page.is_disabled("[data-filter=delay]")
    page.click("#reset")
    assert page.locator("select option").count() == 0
    assert page.evaluate(
        "Array.from(document.querySelectorAll('input[type=file]')).every(f=>!f.files.length)&&!localStorage.length&&!sessionStorage.length"
    )
    assert page.locator("img").count() == 1
    assert not errors, errors

    assert not [r for r in requests if not r.startswith("blob:")]
    print(engine.name, "passed without network requests during the audit")
    b.close()


with sync_playwright() as pw:
    for browser in [pw.chromium, pw.firefox, pw.webkit]:
        verify(browser)
