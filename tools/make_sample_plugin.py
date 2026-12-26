"""Build the bundled sample plugin (hello-badge) as a .kpkg package.

The WASM module is written by hand so the repository ships a working plugin
without requiring TinyGo at build time. It exports:
  memory, kp_alloc(len)->ptr, kp_dispatch(hook,ptr,len)->ptr
and returns a JSON document stored in its data segment.
"""
import io
import json
import os
import struct
import zipfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
OUT = os.path.join(ROOT, "plugins", "catalog")
WASM_NAME = "hello-badge.wasm"

RESPONSE = {
    "ok": True,
    "html": '<div class="kp-badge">由 WASM 插件注入 · hello-badge</div>',
}


def leb(n):
    out = bytearray()
    while True:
        b = n & 0x7F
        n >>= 7
        if n:
            out.append(b | 0x80)
        else:
            out.append(b)
            return bytes(out)


def section(sid, payload):
    return bytes([sid]) + leb(len(payload)) + payload


def build_wasm():
    payload = json.dumps(RESPONSE, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
    data_offset = 1024
    data = struct.pack("<I", len(payload)) + payload

    types = b"\x02"
    types += b"\x60\x01\x7f\x01\x7f"  # (i32) -> i32  kp_alloc
    types += b"\x60\x03\x7f\x7f\x7f\x01\x7f"  # (i32,i32,i32) -> i32 kp_dispatch
    funcs = b"\x02\x00\x01"
    memory = b"\x01\x00\x02"  # one memory, flags 0 (min only), 2 pages
    exports = b"\x03"
    exports += leb(6) + b"memory" + b"\x02" + leb(0)
    exports += leb(8) + b"kp_alloc" + b"\x00" + leb(0)
    exports += leb(11) + b"kp_dispatch" + b"\x00" + leb(1)
    code = b"\x02"
    body0 = b"\x00" + b"\x41" + leb(65536) + b"\x0b"  # locals 0; i32.const 65536; end
    body1 = b"\x00" + b"\x41" + leb(data_offset) + b"\x0b"  # locals 0; i32.const 1024; end
    code += leb(len(body0)) + body0
    code += leb(len(body1)) + body1
    data_sec = b"\x01\x00" + b"\x41" + leb(data_offset) + b"\x0b" + leb(len(data)) + data

    module = b"\x00asm\x01\x00\x00\x00"
    module += section(1, types)
    module += section(3, funcs)
    module += section(5, memory)
    module += section(7, exports)
    module += section(10, code)
    module += section(11, data_sec)
    return module


MANIFEST = """id: hello-badge
name: 示例徽章
version: 1.0.0
author: Kernpad
description: 在每个页面页脚注入一个小徽章的示例 WASM 插件，用来验证插件运行时。
entry: plugin.wasm
hooks:
  - slot.render
permissions: []
"""

README = """# hello-badge

示例插件，用来验证 Kernpad 的 WASM 插件运行时。

- Hook：`slot.render`（在主题的 slot 中注入 HTML）
- ABI：`kp_alloc(len) -> ptr`，`kp_dispatch(hook, ptr, len) -> ptr`，返回 `{"ok":true,"html":"..."}`

安装：后台「插件 → 安装 .kpkg」选择本包，或直接放入数据目录的 `plugins/` 后重启。
"""


def main():
    os.makedirs(OUT, exist_ok=True)
    wasm = build_wasm()
    wasm_path = os.path.join(OUT, WASM_NAME)
    with open(wasm_path, "wb") as f:
        f.write(wasm)
    pkg_path = os.path.join(OUT, "hello-badge.kpkg")
    with zipfile.ZipFile(pkg_path, "w", zipfile.ZIP_DEFLATED) as z:
        z.writestr("manifest.yaml", MANIFEST)
        z.writestr("plugin.wasm", wasm)
        z.writestr("README.md", README)
    catalog = [
        {
            "id": "hello-badge",
            "name": "示例徽章",
            "version": "1.0.0",
            "description": "在页面页脚注入一个徽章，验证 WASM 插件运行时是否正常。",
            "author": "Kernpad",
            "downloads": 128,
            "verified": True,
            "file": "hello-badge.kpkg",
        }
    ]
    with open(os.path.join(OUT, "catalog.json"), "w", encoding="utf-8") as f:
        json.dump(catalog, f, ensure_ascii=False, indent=2)
    print("plugin written:", pkg_path, len(wasm), "bytes wasm")


if __name__ == "__main__":
    main()
