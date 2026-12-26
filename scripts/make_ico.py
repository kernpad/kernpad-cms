from PIL import Image

src = r"assets/brand/icon-512.png"
out = r"assets/brand/kernpad.ico"
img = Image.open(src).convert("RGBA")
sizes = [(256, 256), (128, 128), (64, 64), (48, 48), (32, 32), (16, 16)]
img.save(out, format="ICO", sizes=sizes)
print("ico written", out)
