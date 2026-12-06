"""Run with Python Playwright and an installed Chromium. No ECU or vendor data."""
import argparse
import asyncio
from pathlib import Path
import subprocess
import tempfile

from playwright.async_api import async_playwright


async def check(binary, chromium):
    with tempfile.TemporaryDirectory() as data:
        process = subprocess.Popen(
            [str(Path(binary).resolve()), "-addr", "127.0.0.1:0", "-data", data, "-logs", data,
             "-token", "fixture", "-no-browser"], stdout=subprocess.PIPE, text=True
        )
        try:
            base = next(line.strip().split("/?")[0] for line in process.stdout
                        if "http://127.0.0.1:" in line)
            async with async_playwright() as pw:
                browser = await pw.chromium.launch(executable_path=chromium)
                page = await browser.new_page()
                await page.goto(base + "/?t=fixture", wait_until="domcontentloaded")
                demo = await page.request.post(base + "/api/demo",
                    headers={"X-GC8-Token": "fixture", "Origin": base}, data={})
                assert demo.ok, f"Demo setup failed: {demo.status}"
                await page.goto(base + "/?t=fixture#maps/base_spark_mt", wait_until="domcontentloaded")
                await page.locator(".map-head code").filter(has_text="base_spark_mt").wait_for()
                gate = asyncio.Event()

                async def delay(route):
                    if "id=learned_spark_mt" in route.request.url:
                        await gate.wait()
                    await route.continue_()

                await page.route("**/api/map?*", delay)
                try:
                    await page.locator('button.item[title="learned_spark_mt"]').click()
                    await page.wait_for_function("location.hash.endsWith('learned_spark_mt')")
                    heading = page.locator(".map-head code")
                    action = page.get_by_role("button", name="Set", exact=True)
                    field = page.get_by_label("Number for the edit buttons")
                    if (await heading.count() and await heading.text_content() == "base_spark_mt"
                            and await action.count() and await action.is_enabled()
                            and await field.count() and await field.is_editable()):
                        await field.fill("3")
                        async with page.expect_response(lambda r: "/api/edit" in r.url) as response:
                            await action.click()
                        reply = await response.value
                        if reply.ok:
                            changes = (await reply.json()).get("result", {}).get("changes", [])
                            print("Visible map: base_spark_mt; committed edits:", changes)
                            assert all(c["map"] in
                                       {"base_spark_mt", "base_spark_at"} for c in changes), (
                                "Editing the displayed base map changed a different map"
                            )
                finally:
                    gate.set()
                    await browser.close()
        finally:
            process.terminate()
            process.wait(timeout=10)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("binary", help="path to the gc8tune executable")
    parser.add_argument("--chromium", help="path to a local Chromium executable")
    args = parser.parse_args()
    asyncio.run(check(args.binary, args.chromium))
