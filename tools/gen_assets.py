"""Generate brand raster assets (favicon, touch icon, OG image, theme screenshot).

Run with the bundled Python: python tools/gen_assets.py
"""
import math
import os

from PIL import Image, ImageDraw, ImageFilter, ImageFont

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
BRAND = os.path.join(ROOT, "assets", "brand")
THEME = os.path.join(ROOT, "themes", "nova")

INDIGO = (79, 70, 229)
VIOLET = (168, 85, 247)
DEEP = (30, 27, 75)
WHITE = (249, 250, 254)


def gradient(size, start=INDIGO, end=VIOLET):
    w, h = size
    img = Image.new("RGB", (w, h))
    px = img.load()
    for y in range(h):
        for x in range(w):
            t = (x / max(w - 1, 1) * 0.6) + (y / max(h - 1, 1) * 0.4)
            px[x, y] = (
                int(start[0] + (end[0] - start[0]) * t),
                int(start[1] + (end[1] - start[1]) * t),
                int(start[2] + (end[2] - start[2]) * t),
            )
    return img


def rounded_mask(size, radius):
    mask = Image.new("L", size, 0)
    d = ImageDraw.Draw(mask)
    d.rounded_rectangle([0, 0, size[0] - 1, size[1] - 1], radius=radius, fill=255)
    return mask


def draw_k(size, scale=1.0):
    """White K on a transparent layer, following the brand geometry."""
    layer = Image.new("RGBA", size, (0, 0, 0, 0))
    d = ImageDraw.Draw(layer)
    s = scale
    stem_w = int(128 * s)
    x = int(230 * s)
    y0 = int(236 * s)
    y1 = y0 + int(552 * s)
    d.rounded_rectangle([x, y0, x + stem_w, y1], radius=int(48 * s), fill=(255, 255, 255, 255))
    cx, cy = x + stem_w // 2, (y0 + y1) // 2
    arm_w = int(140 * s)
    length = int(320 * s)
    for sign in (-1, 1):
        ang = math.radians(33.07) * sign
        ex = cx + math.cos(ang) * length
        ey = cy + math.sin(ang) * length
        d.line([(cx, cy), (ex, ey)], fill=(255, 255, 255, 255), width=arm_w)
        d.ellipse([ex - arm_w / 2, ey - arm_w / 2, ex + arm_w / 2, ey + arm_w / 2], fill=(255, 255, 255, 255))
    d.ellipse([cx - arm_w / 2, cy - arm_w / 2, cx + arm_w / 2, cy + arm_w / 2], fill=(255, 255, 255, 255))
    return layer


def brand_icon(px):
    grad = gradient((px, px)).convert("RGBA")
    icon = Image.new("RGBA", (px, px), (0, 0, 0, 0))
    icon.paste(grad, (0, 0), rounded_mask((px, px), int(px * 224 / 1024)))
    k = draw_k((px, px), px / 1024)
    icon.alpha_composite(k)
    return icon


def load_font(size, bold=True):
    candidates = [
        r"C:\Windows\Fonts\msyhbd.ttc" if bold else r"C:\Windows\Fonts\msyh.ttc",
        r"C:\Windows\Fonts\segoeuib.ttf" if bold else r"C:\Windows\Fonts\segoeui.ttf",
        r"C:\Windows\Fonts\arialbd.ttf" if bold else r"C:\Windows\Fonts\arial.ttf",
    ]
    for c in candidates:
        if os.path.exists(c):
            try:
                return ImageFont.truetype(c, size)
            except OSError:
                continue
    return ImageFont.load_default()


def og_image(path):
    W, H = 1200, 630
    img = Image.new("RGB", (W, H), DEEP)
    d = ImageDraw.Draw(img)
    for r in range(700, 0, -6):
        alpha = int(38 * (1 - r / 700))
        d.ellipse([W - r - 60, -r // 2, W + r - 60, r // 2], fill=(30 + alpha, 27 + alpha, 90 + alpha))
    for r in range(600, 0, -8):
        d.ellipse([-r // 2, H - r, r // 2, H + r], fill=(34, 31, 96))
    icon = brand_icon(280)
    img.paste(icon, (90, 175), icon)
    title = load_font(112, True)
    sub = load_font(42, False)
    d.text((420, 208), "Kernpad", font=title, fill=(255, 255, 255))
    d.text((426, 340), "独立写作与发布系统", font=sub, fill=(196, 190, 255))
    img.save(path, "PNG", optimize=True)


def theme_screenshot(path):
    W, H = 1200, 900
    img = Image.new("RGB", (W, H), (249, 250, 254))
    d = ImageDraw.Draw(img)
    # header
    d.rectangle([0, 0, W, 72], fill=(255, 255, 255))
    d.line([(0, 72), (W, 72)], fill=(230, 228, 245), width=1)
    icon = brand_icon(40)
    img.paste(icon, (48, 16), icon)
    d.text((100, 22), "Kernpad", font=load_font(26, True), fill=DEEP)
    for i, label in enumerate(["首页", "归档", "分类", "标签", "关于"]):
        d.text((520 + i * 110, 26), label, font=load_font(20, False), fill=(70, 66, 110))
    # hero card
    hero = gradient((W - 96, 320)).convert("RGB")
    mask = rounded_mask((W - 96, 320), 28)
    img.paste(hero, (48, 112), mask)
    hi = brand_icon(150)
    img.paste(hi, (110, 190), hi)
    d.text((320, 168), "写下想法，让它们生长", font=load_font(52, True), fill=(255, 255, 255))
    d.text((322, 250), "Kernpad 是一个快、稳、可扩展的独立写作与发布系统。", font=load_font(24, False), fill=(226, 222, 255))
    # cards
    for i in range(3):
        x = 48 + i * ((W - 96 - 48) / 3 + 24)
        w = (W - 96 - 48) / 3
        d.rounded_rectangle([x, 480, x + w, 780], radius=24, fill=(255, 255, 255), outline=(232, 230, 246))
        d.rounded_rectangle([x + 24, 504, x + w - 24, 620], radius=16, fill=(238, 236, 255))
        d.text((x + 28, 648), "示例文章标题", font=load_font(26, True), fill=DEEP)
        d.text((x + 28, 692), "一段关于独立写作、发布与自托管的摘要。", font=load_font(18, False), fill=(104, 100, 140))
        d.text((x + 28, 736), "2026-12-08 · 4 分钟", font=load_font(16, False), fill=(140, 136, 170))
    img.save(path, "PNG", optimize=True)


def main():
    os.makedirs(BRAND, exist_ok=True)
    os.makedirs(os.path.join(THEME, "assets", "img"), exist_ok=True)
    brand_icon(512).save(os.path.join(BRAND, "icon-512.png"), "PNG", optimize=True)
    brand_icon(180).save(os.path.join(BRAND, "apple-touch-icon.png"), "PNG", optimize=True)
    brand_icon(32).save(os.path.join(BRAND, "favicon-32.png"), "PNG", optimize=True)
    brand_icon(256).save(
        os.path.join(BRAND, "favicon.ico"),
        sizes=[(16, 16), (32, 32), (48, 48)],
    )
    og_image(os.path.join(BRAND, "og-default.png"))
    theme_screenshot(os.path.join(THEME, "screenshot.png"))
    print("assets written")


if __name__ == "__main__":
    main()
