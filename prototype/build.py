#!/usr/bin/env python3
"""把原型打包成一个可以直接双击打开的 HTML 文件。

用法：python3 build.py            # 输出 omni-prototype.html
      python3 build.py out.html   # 指定输出路径

做法：把 index.html 里引用的本地 styles.css、*.js 和 vendor/ 下的 lucide 图标库原样内联进去，
生成的文件不依赖任何本地文件，离线也能显示图标。
只有 Google Fonts 仍从 CDN 加载：离线时字体回退为系统字体（苹方 / 微软雅黑 / 等宽字体），不影响使用。
改完源码后重新运行本脚本即可，单文件不要手改。
图标库版本：vendor/lucide-0.469.0.min.js（ISC 许可，来自 https://unpkg.com/lucide@0.469.0/dist/umd/lucide.min.js）。
"""
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent
OUT = pathlib.Path(sys.argv[1]) if len(sys.argv) > 1 else ROOT / 'omni-prototype.html'


def read(name):
    return (ROOT / name).read_text(encoding='utf-8')


def inline_css(m):
    css = read(m.group(1)).replace('</style', '<\\/style')
    return f'<style>\n/* ==== {m.group(1)} ==== */\n{css}\n</style>'


def inline_js(m):
    # 在 <script> 中出现 "</script" 会提前结束标签；JS 里 "<\/" 与 "</" 等价
    js = read(m.group(1)).replace('</script', '<\\/script').replace('<!--', '<\\!--')
    return f'<script>\n/* ==== {m.group(1)} ==== */\n{js}\n</script>'


html = read('index.html')
html, n_css = re.subn(r'<link rel="stylesheet" href="(?!https?:)([^"]+)">', inline_css, html)
html, n_js = re.subn(r'<script src="(?!https?:)([^"]+)"></script>', inline_js, html)
external_js = re.findall(r'<script src="(https?:[^"]+)"', html)
if external_js:
    sys.exit(f'还有从网络加载的脚本，单文件离线时会失效：{external_js}')
html = html.replace('<title>Omni · Agent-first IDE 原型</title>',
                    '<title>Omni · Agent-first IDE 原型</title>\n<!-- 由 build.py 生成的单文件版本，请修改源码后重新生成 -->', 1)
left = re.findall(r'(?:src|href)="(?!https?:|#|data:)([^"]+\.(?:js|css))"', html)
if left:
    sys.exit(f'还有未内联的本地资源：{left}')
OUT.write_text(html, encoding='utf-8')
print(f'已生成 {OUT}（{OUT.stat().st_size / 1024:.0f} KB，内联 {n_css} 个样式表、{n_js} 个脚本）')
