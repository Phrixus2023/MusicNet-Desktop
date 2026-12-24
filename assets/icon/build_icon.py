from PIL import Image, ImageDraw, ImageChops
import os

BASE = r'D:\Work\OpenCodeProject\MusicNet-Desktop'
ICON_DIR = os.path.join(BASE, 'assets', 'icon')


def _smooth(a, b, x):
    if x <= a:
        return 0.0
    if x >= b:
        return 1.0
    t = (x - a) / (b - a)
    return t * t * (3 - 2 * t)


def brighten_subject(src):
    """保持最初的深蓝背景与青绿点线音符，只把音符主体和节点稍微提亮。"""
    W, H = src.size
    px = src.load()
    for y in range(H):
        for x in range(W):
            r, g, b, a = px[x, y]
            if a == 0:
                continue
            lum = 0.299 * r + 0.587 * g + 0.114 * b
            t = _smooth(48, 115, lum)
            if t <= 0:
                continue
            factor = 1.0 + 0.22 * t
            px[x, y] = (
                min(255, int(r * factor)),
                min(255, int(g * factor)),
                min(255, int(b * factor)),
                a,
            )
    return src


src = brighten_subject(Image.open(os.path.join(ICON_DIR, 'icon_master_nodes.png')).convert('RGBA'))
W, H = src.size
SS = 2
mask = Image.new('L', (W * SS, H * SS), 0)
d = ImageDraw.Draw(mask)
radius = 300 * SS
d.rounded_rectangle([0, 0, W * SS - 1, H * SS - 1], radius=radius, fill=255)
mask = mask.resize((W, H), Image.LANCZOS)
src.putalpha(ImageChops.darker(src.getchannel('A'), mask))

# 校验：蒙版内不应残留母版白角
px = src.load()
white = 0
for y in range(H):
    for x in range(W):
        r, g, b, a = px[x, y]
        if a > 200 and r > 235 and g > 235 and b > 235:
            white += 1
print('near-white pixels inside mask:', white)

master = src.resize((1024, 1024), Image.LANCZOS)
master.save(os.path.join(ICON_DIR, 'appicon.png'))
master.save(os.path.join(ICON_DIR, 'icon.png'))
master.resize((512, 512), Image.LANCZOS).save(os.path.join(BASE, 'docs', 'icon.png'))
master.save(os.path.join(ICON_DIR, 'icon.ico'), format='ICO', sizes=[(256, 256), (128, 128), (64, 64), (48, 48), (32, 32), (16, 16)])

# Wails 约定的 build 资源
os.makedirs(os.path.join(BASE, 'build', 'windows'), exist_ok=True)
master.save(os.path.join(BASE, 'build', 'appicon.png'))
master.save(os.path.join(BASE, 'build', 'windows', 'icon.ico'), format='ICO', sizes=[(256, 256), (128, 128), (64, 64), (48, 48), (32, 32), (16, 16)])

# 前端使用的图标
fd = os.path.join(BASE, 'frontend', 'dist')
master.resize((128, 128), Image.LANCZOS).save(os.path.join(fd, 'icon-128.png'))
master.resize((64, 64), Image.LANCZOS).save(os.path.join(fd, 'icon-64.png'))
master.resize((32, 32), Image.LANCZOS).save(os.path.join(fd, 'favicon-32.png'))

# 预览图：深色 / 浅色背景与多尺寸
preview = Image.new('RGB', (920, 460), (28, 30, 38))
dp = ImageDraw.Draw(preview)
dp.rectangle([460, 0, 920, 460], fill=(238, 240, 245))
for i, bg in enumerate([(28, 30, 38), (238, 240, 245)]):
    ox = i * 460
    big = master.resize((192, 192), Image.LANCZOS)
    preview.paste(big, (ox + 30, 40), big)
    x = ox + 250
    for sz in (128, 64, 48, 32, 16):
        ic = master.resize((sz, sz), Image.LANCZOS)
        preview.paste(ic, (x, 50), ic)
        x += sz + 16
        if x > ox + 440:
            x = ox + 250
    # 小尺寸放大预览（最近邻）
    x = ox + 250
    for sz in (32, 16):
        ic = master.resize((sz, sz), Image.LANCZOS).resize((sz * 4, sz * 4), Image.NEAREST)
        preview.paste(ic, (x, 190), ic)
        x += sz * 4 + 24
preview.save(os.path.join(ICON_DIR, 'preview.png'))
print('outputs written')