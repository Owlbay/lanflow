#!/usr/bin/env python3
"""参考稿：三道波浪应用图标的画法和定稿参数。不参与构建，实现时把这套画法
写进 scripts/icon（Go），画出来的图应与 icon-light.png、icon-dark.png 一致。

    python3 draw.py <现有的 icon.svg> <现有的 icon-dark.svg> <输出目录>

底板（base 组）原样取自两份现有文件；波浪、波浪的投影和底板的外投影在这里画。
只用项目渲染器（MyGo ui.ParseSVG）画得出的东西：路径、描边、渐变，不用滤镜，
所以柔和的投影和圆管的明暗都是一叠描边。"""
import re
import sys

LIGHT_SRC, DARK_SRC, OUT = sys.argv[1:4]

# --- 定稿参数 -----------------------------------------------------------------

YS = (368, 512, 656)   # 三道波浪的中线，自上而下
W = 63                 # 线宽，圆头
AMP = 67.5             # 控制点的上下偏移；x 从 260 到 764
LIFT = (34, 26, 19)    # 三道波浪离底板的高度：投影向下的偏移，上面的最高

LIGHT = dict(
    tubes=[  # 每道波浪从背光到受光的颜色
        [(0, '#0c0c0d'), (0.30, '#232325'), (0.62, '#3e3e41'), (1, '#737378')],
        [(0, '#2a2a2c'), (0.30, '#4b4b4f'), (0.62, '#6b6b70'), (1, '#98989d')],
        [(0, '#5c5c60'), (0.30, '#828287'), (0.62, '#a3a3a8'), (1, '#c9c9cd')],
    ],
    shade='#161616', alpha=(0.22, 0.19, 0.16),       # 波浪的投影
    plate=('#111111', 0.26, 0.10),                   # 底板外投影：颜色、大投影和贴边投影的最深处
)
DARK = dict(  # 备选 1（开放问题 1）
    tubes=[
        [(0, '#9a9a9f'), (0.30, '#d6d6da'), (0.62, '#f6f6f8'), (1, '#ffffff')],
        [(0, '#808085'), (0.30, '#b9b9be'), (0.62, '#dcdcdf'), (1, '#f1f1f3')],
        [(0, '#66666b'), (0.30, '#9b9ba0'), (0.62, '#bfbfc3'), (1, '#dadadd')],
    ],
    shade='#000000', alpha=(0.32, 0.27, 0.22),
    plate=('#000000', 0.34, 0.136),
)

# --- 画法 ---------------------------------------------------------------------


def mix(c1, c2, t):
    a = [int(c1[i:i + 2], 16) for i in (1, 3, 5)]
    b = [int(c2[i:i + 2], 16) for i in (1, 3, 5)]
    return '#%02x%02x%02x' % tuple(round(a[i] + (b[i] - a[i]) * t) for i in range(3))


def ramp(stops, t):
    for (p0, c0), (p1, c1) in zip(stops, stops[1:]):
        if t <= p1:
            return mix(c0, c1, (t - p0) / (p1 - p0) if p1 > p0 else 0)
    return stops[-1][1]


def wave(y, dx=0.0, dy=0.0):
    """0.1.x 图标的波浪：M260 y c85.5-67.5 166.5-67.5 252 0 s166.5 67.5 252 0，写成绝对坐标。"""
    pts = [(260, 0), (345.5, -AMP), (426.5, -AMP), (512, 0), (597.5, AMP), (678.5, AMP), (764, 0)]
    q = ['%.2f,%.2f' % (x + dx, y + v + dy) for x, v in pts]
    return 'M%s C%s %s %s C%s %s %s' % tuple(q)


def stroke(d, color, width, opacity=1.0):
    o = '' if opacity >= 1 else ' stroke-opacity="%.3f"' % opacity
    return ('<path d="%s" fill="none" stroke="%s" stroke-width="%.2f" stroke-linecap="round" stroke-linejoin="round"%s/>'
            % (d, color, width, o))


def shadow(y, w, color, off, spread, alpha, layers):
    """柔和的投影：从宽而淡到窄，每层加一点。"""
    out = []
    for j in range(layers):
        t = j / (layers - 1)
        out.append(stroke(wave(y, off[0], off[1]), color, w + spread * (1 - t) ** 1.6, alpha / layers * 1.9))
    return out


def tube(y, w, stops, light=(-0.06, -0.29), shrink=0.84, layers=22):
    """圆管，光从左上来：描边一层比一层窄，并向光的方向挪。"""
    out = []
    for i in range(layers):
        t = i / (layers - 1)
        e = t ** 0.85
        out.append(stroke(wave(y, light[0] * w * e, light[1] * w * e), ramp(stops, t), w * (1 - shrink * e)))
    return out


def waves(look):
    out = []
    for k in (2, 1, 0):  # 自下而上画，上面一道的投影才会落在下面一道上
        y, lift, a = YS[k], LIFT[k], look['alpha'][k]
        out += shadow(y, W * 0.80, look['shade'], (lift * 0.35, lift), lift * 1.9, a, 18)
        out += shadow(y, W * 0.82, look['shade'], (1, lift * 0.32), 6, a * 0.45, 4)
        out += tube(y, W, look['tubes'][k])
    return '\n'.join(out)


def plate_shadow(outline, color, dy, spread, alpha, layers):
    """底板的外投影：底板轮廓从大到小叠起来，以底板边缘为中心渐隐，没有硬边。"""
    out = []
    for j in range(layers):
        t = j / (layers - 1)
        s = 1 + spread * (1 - 2 * t) / 412.0

        def f(m, s=s):
            x, y = float(m.group(1)), float(m.group(2))
            return '%.2f,%.2f' % (512 + (x - 512) * s, 512 + (y - 512) * s + dy)
        out.append('<path d="%s" fill="%s" fill-opacity="%.4f"/>'
                   % (re.sub(r'(-?[\d.]+),(-?[\d.]+)', f, outline), color, alpha / layers * 1.9))
    return '\n'.join(out)


def draw(src, look):
    doc = open(src).read()
    base = doc.split('<g id="base">')[1].split('</g>\n<g id="swallow">')[0]
    outline = re.search(r'<path d="(M924,512 [^"]+)"', base).group(1)  # 底板轮廓：base 组的第一条路径
    color, wide, tight = look['plate']
    shade = plate_shadow(outline, color, 20, 36, wide, 26) + '\n' + plate_shadow(outline, color, 3, 5, tight, 8)
    return ('<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">\n'
            '<g id="shadow">\n%s\n</g>\n<g id="base">%s</g>\n<g id="waves">\n%s\n</g>\n</svg>\n' % (shade, base, waves(look)))


open(OUT + '/icon.svg', 'w').write(draw(LIGHT_SRC, LIGHT))
open(OUT + '/icon-dark.svg', 'w').write(draw(DARK_SRC, DARK))
