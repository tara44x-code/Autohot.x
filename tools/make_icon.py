"""Render the icon and write icon.png, icon.ico and the rsrc_windows_*.syso files."""
import struct, io, pathlib
from PIL import Image
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent
def render(pg, svg, s):
    pg.set_viewport_size({'width': 1024, 'height': 1024})
    pg.set_content(f'<body style="margin:0;background:transparent"><style>svg{{width:1024px;height:1024px;display:block}}</style>{svg}</body>')
    im = Image.open(io.BytesIO(pg.screenshot(omit_background=True))).convert('RGBA')
    return im.resize((s, s), Image.LANCZOS)
def png(im):
    b = io.BytesIO(); im.save(b, 'PNG', optimize=True); return b.getvalue()
def dib(im):  # classic 32-bit icon image: the most compatible form for small sizes
    w, h = im.size
    row = ((w + 31) // 32) * 4
    return struct.pack('<IiiHHIIiiII', 40, w, h * 2, 1, 32, 0, 0, 0, 0, 0, 0) + im.transpose(Image.FLIP_TOP_BOTTOM).tobytes('raw', 'BGRA') + bytes(row * h)
big, small = (root/'assets/icon.svg').read_text(), (root/'assets/icon-small.svg').read_text()
with sync_playwright() as p:
    b = p.chromium.launch(); pg = b.new_page()
    ims = {s: render(pg, small if s <= 32 else big, s) for s in (16, 20, 24, 32, 48, 64, 256)}
    b.close()
(root/'assets/icon.png').write_bytes(png(ims[256]))
data = {s: png(i) if s == 256 else dib(i) for s, i in ims.items()}
ent = lambda s: struct.pack('<BBBBHHI', s % 256, s % 256, 0, 0, 1, 32, len(data[s]))
off, head, body = 6 + 16 * len(data), struct.pack('<HHH', 0, 1, len(data)), b''
for s in data:
    head += ent(s) + struct.pack('<I', off + len(body)); body += data[s]
(root/'assets/icon.ico').write_bytes(head + body)

group = struct.pack('<HHH', 0, 1, len(data)) + b''.join(ent(s) + struct.pack('<H', i + 1) for i, s in enumerate(data))
manifest = b'''<?xml version="1.0" encoding="UTF-8" standalone="yes"?><assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0"><trustInfo xmlns="urn:schemas-microsoft-com:asm.v3"><security><requestedPrivileges><requestedExecutionLevel level="asInvoker" uiAccess="false"/></requestedPrivileges></security></trustInfo><compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1"><application><supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/></application></compatibility></assembly>'''
def pad(b): return b + bytes(-len(b) % 4)
def node(key, val=b'', kids=b'', text=False):
    k = (key + '\0').encode('utf-16le')
    h = pad(bytes(6) + k)[6:]
    b = pad(h_ := bytes(6) + h) + val
    if kids: b = pad(b) + kids
    return struct.pack('<HHH', len(b), len(val) // 2 if text else len(val), 1 if text else 0) + b[6:]
strs = b''.join(pad(node(k, (v + '\0').encode('utf-16le'), text=True)) for k, v in {
    'FileDescription': 'Autohot.x mouse effects', 'FileVersion': '1.4.0.0', 'InternalName': 'Autohot.x', 'OriginalFilename': 'Autohot.x.exe', 'ProductName': 'Autohot.x', 'ProductVersion': '1.4.0.0'}.items())
fixed = struct.pack('<13I', 0xFEEF04BD, 0x10000, 0x10004, 0, 0x10004, 0, 0x3F, 0, 0x40004, 1, 0, 0, 0)
ver = node('VS_VERSION_INFO', fixed, pad(node('StringFileInfo', kids=node('040904B0', kids=strs, text=True), text=True)) + node('VarFileInfo', kids=node('Translation', struct.pack('<HH', 0x409, 1200)), text=True))
res = {3: {i + 1: data[s] for i, s in enumerate(data)}, 14: {1: group}, 16: {1: ver}, 24: {1: manifest}}
n = sum(map(len, res.values()))
l2 = 16 + 8 * len(res); l3 = l2 + sum(16 + 8 * len(v) for v in res.values()); de = l3 + 24 * n; blob = de + 16 * n
d1 = struct.pack('<IIHHHH', 0, 0, 0, 0, 0, len(res)); d2 = d3 = d4 = blobs = b''; rel = []; j = 0
for t, items in res.items():
    d1 += struct.pack('<II', t, 0x80000000 | (l2 + len(d2)))
    d2 += struct.pack('<IIHHHH', 0, 0, 0, 0, 0, len(items))
    for i, v in items.items():
        d2 += struct.pack('<II', i, 0x80000000 | (l3 + 24 * j))
        d3 += struct.pack('<IIHHHHII', 0, 0, 0, 0, 0, 1, 0x409, de + 16 * j)
        rel.append(de + 16 * j)
        d4 += struct.pack('<IIII', blob + len(blobs), len(v), 0, 0)
        blobs += v + bytes(-len(v) % 8); j += 1
sec = d1 + d2 + d3 + d4 + blobs
raw = 20 + 40
for arch, machine, kind in (('amd64', 0x8664, 3), ('386', 0x14C, 7)):  # address-relative relocations
    rels = b''.join(struct.pack('<IIH', r, 0, kind) for r in rel)
    coff = struct.pack('<HHIIIHH', machine, 1, 0, raw + len(sec) + len(rels), 1, 0, 0)
    coff += struct.pack('<8sIIIIIIHHI', b'.rsrc', 0, 0, len(sec), raw, raw + len(sec), 0, len(rel), 0, 0x40000040)
    coff += sec + rels + struct.pack('<8sIhHBB', b'.rsrc', 0, 1, 0, 3, 0) + struct.pack('<I', 4)
    (root/f'rsrc_windows_{arch}.syso').write_bytes(coff)
sheet = Image.new('RGB', (420, 280), '#d8dde6'); x = 0
sheet.paste(ims[256], (0, 0), ims[256])
for k, s in enumerate((64, 48, 32, 24, 20, 16)): sheet.paste(ims[s], (290, [0, 70, 125, 165, 195, 220][k]), ims[s])
sheet.save('/tmp/icon.png')
