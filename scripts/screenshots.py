#!/usr/bin/env python3
"""Walk through FastGroups with Playwright and save screenshots.

    pip install playwright && playwright install chromium
    python scripts/screenshots.py --base http://localhost:8080 --out docs/demo/frames

Frames are numbered in walkthrough order so scripts/build_demo_gif.sh can turn
them into docs/demo/fastgroups-walkthrough.gif. Uses only synthetic demo data.
Pass --upload to also post a message, an image and a video (writes to the target!).
"""
import argparse
import pathlib
import time

from playwright.sync_api import sync_playwright

ROOT = pathlib.Path(__file__).resolve().parents[1]
SEED = ROOT / "seed" / "media"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default="http://localhost:8080")
    ap.add_argument("--out", default=str(ROOT / "docs" / "demo" / "frames"))
    ap.add_argument("--upload", action="store_true", help="post a text, an image and a video")
    ap.add_argument("--persona", default="Mari Tamm")
    ap.add_argument("--group", default="Tartu jooksuklubi")
    ap.add_argument("--host-map", default="", help='pre-DNS check, e.g. "groups.fastsme.com=191.218.164.166"')
    args = ap.parse_args()
    out = pathlib.Path(args.out)
    out.mkdir(parents=True, exist_ok=True)
    n = [0]

    def shot(page, name):
        n[0] += 1
        p = out / f"{n[0]:02d}-{name}.png"
        page.wait_for_timeout(400)
        page.screenshot(path=str(p))
        print("saved", p)

    with sync_playwright() as pw:
        launch_args, insecure = [], False
        if args.host_map:
            host, ip = args.host_map.split("=", 1)
            launch_args, insecure = [f"--host-resolver-rules=MAP {host} {ip}"], True
        browser = pw.chromium.launch(args=launch_args)
        ctx = browser.new_context(viewport={"width": 1280, "height": 800}, device_scale_factor=1, locale="et-EE", ignore_https_errors=insecure)
        page = ctx.new_page()
        page.goto(args.base + "/login")
        shot(page, "login")
        page.get_by_role("button", name=args.persona).click()
        page.wait_for_selector("[data-testid=group-item]")
        shot(page, "groups")
        page.locator("[data-testid=group-item]", has_text=args.group).first.click()
        page.wait_for_selector("#composer")
        page.wait_for_timeout(600)
        shot(page, "group-chat")
        if args.upload:
            stamp = time.strftime("%H:%M")
            page.fill("[data-testid=body-input]", f"Tere kõigile! Testisõnum kell {stamp} 👋")
            page.click("[data-testid=send]")
            page.wait_for_selector(f".msg.mine >> text=Testisõnum kell {stamp}")
            shot(page, "message-sent")
            page.set_input_files("[data-testid=file-input]", str(SEED / "saaremaa-rand.jpg"))
            page.fill("[data-testid=body-input]", "Pilt Saaremaalt 📷")
            shot(page, "image-preview")
            page.click("[data-testid=send]")
            page.wait_for_selector(".msg.mine >> text=Pilt Saaremaalt")
            page.wait_for_timeout(800)
            shot(page, "image-sent")
            page.set_input_files("[data-testid=file-input]", str(SEED / "lainetus.mp4"))
            page.fill("[data-testid=body-input]", "Ja lühike video 🎬")
            page.click("[data-testid=send]")
            page.wait_for_selector(".msg.mine >> text=Ja lühike video")
            page.wait_for_timeout(1200)
            shot(page, "video-sent")
        page.click("[data-testid=group-info]")
        page.wait_for_selector("[data-testid=drawer]")
        page.wait_for_timeout(700)
        shot(page, "group-info")
        page.keyboard.press("Escape")
        page.click("[data-testid=new-group]")
        page.wait_for_selector("[data-testid=new-group-form]")
        shot(page, "new-group")
        page.keyboard.press("Escape")
        # mobile
        m = browser.new_context(viewport={"width": 390, "height": 844}, device_scale_factor=2, is_mobile=True, has_touch=True, ignore_https_errors=insecure)
        m.add_cookies(ctx.cookies())
        mp = m.new_page()
        mp.goto(args.base + "/")
        mp.wait_for_selector("[data-testid=group-item]")
        shot(mp, "mobile-groups")
        mp.locator("[data-testid=group-item]", has_text="Rabamatkad").first.click()
        mp.wait_for_selector("#composer")
        mp.wait_for_timeout(800)
        shot(mp, "mobile-chat")
        browser.close()


if __name__ == "__main__":
    main()
