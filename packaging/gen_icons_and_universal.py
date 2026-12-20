#!/usr/bin/env python3
"""
QuantPulse Native Icon, Apple 16KB-Aligned Universal Mach-O & UDIF UDZO DMG Builder
"""
import base64
import os
import struct
import subprocess
import sys
import uuid
import zlib
from PIL import Image


def build_icons(svg_path: str, out_dir: str) -> None:
    os.makedirs(out_dir, exist_ok=True)
    sizes = [16, 32, 48, 64, 128, 256, 512, 1024]
    png_map = {}
    for sz in sizes:
        out_png = os.path.join(out_dir, f"icon_{sz}.png")
        subprocess.run(
            ["rsvg-convert", "-w", str(sz), "-h", str(sz), svg_path, "-o", out_png],
            check=True,
        )
        png_map[sz] = out_png

    ico_path = os.path.join(out_dir, "QuantPulse.ico")
    base_img = Image.open(png_map[256]).convert("RGBA")
    base_img.save(
        ico_path,
        format="ICO",
        sizes=[(16, 16), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)],
    )

    icns_path = os.path.join(out_dir, "AppIcon.icns")
    res = subprocess.run(
        [
            "png2icns",
            icns_path,
            png_map[16],
            png_map[32],
            png_map[48],
            png_map[128],
            png_map[256],
            png_map[512],
            png_map[1024],
        ],
        capture_output=True,
        text=True,
    )
    if res.returncode != 0:
        subprocess.run(
            [
                "png2icns",
                icns_path,
                png_map[16],
                png_map[32],
                png_map[48],
                png_map[128],
                png_map[256],
                png_map[512],
            ],
            check=True,
        )
    print(f"Generated {ico_path} ({os.path.getsize(ico_path)} B) and {icns_path} ({os.path.getsize(icns_path)} B)")


def build_universal_macho(arm64_path: str, amd64_path: str, out_path: str) -> None:
    with open(amd64_path, "rb") as f:
        amd64_data = f.read()
    with open(arm64_path, "rb") as f:
        arm64_data = f.read()

    MH_MAGIC_64 = 0xFEEDFACF
    m0, cpu0, sub0 = struct.unpack("<III", amd64_data[:12])
    m1, cpu1, sub1 = struct.unpack("<III", arm64_data[:12])
    if m0 != MH_MAGIC_64 or m1 != MH_MAGIC_64:
        raise RuntimeError(f"Expected 64-bit Mach-O slices, got {hex(m0)}, {hex(m1)}")

    ALIGN_BITS = 14
    PAGE_SIZE = 1 << ALIGN_BITS  # 16384 required by Apple Silicon kernel

    offset0 = PAGE_SIZE
    size0 = len(amd64_data)
    offset1 = ((offset0 + size0 + PAGE_SIZE - 1) // PAGE_SIZE) * PAGE_SIZE
    size1 = len(arm64_data)

    FAT_MAGIC = 0xCAFEBABE
    header = struct.pack(">II", FAT_MAGIC, 2)
    arch0 = struct.pack(">IIIII", cpu0, sub0, offset0, size0, ALIGN_BITS)
    arch1 = struct.pack(">IIIII", cpu1, sub1, offset1, size1, ALIGN_BITS)

    with open(out_path, "wb") as out:
        out.write(header)
        out.write(arch0)
        out.write(arch1)
        out.write(b"\x00" * (offset0 - out.tell()))
        out.write(amd64_data)
        out.write(b"\x00" * (offset1 - out.tell()))
        out.write(arm64_data)

    os.chmod(out_path, 0o755)
    print(f"Built Universal Mach-O {out_path} ({os.path.getsize(out_path)} B)")


def build_udzo_dmg(raw_img_path: str, out_dmg_path: str) -> None:
    with open(raw_img_path, "rb") as f:
        raw = f.read()
    if len(raw) % 512 != 0:
        raw += b"\x00" * (512 - (len(raw) % 512))
    total_sectors = len(raw) // 512

    comp_chunks = []
    runs = []
    comp_offset = 0
    CHUNK_SECTORS = 2048
    for s in range(0, total_sectors, CHUNK_SECTORS):
        sc = min(CHUNK_SECTORS, total_sectors - s)
        chunk = raw[s * 512 : (s + sc) * 512]
        z = zlib.compress(chunk, 9)
        runs.append((0x80000005, 0, s, sc, comp_offset, len(z)))
        comp_chunks.append(z)
        comp_offset += len(z)
    runs.append((0xFFFFFFFF, 0, total_sectors, 0, comp_offset, 0))
    comp_data = b"".join(comp_chunks)

    cksum_empty = struct.pack(">II128s", 0, 32, b"\x00" * 128)
    mish_hdr = (
        struct.pack(">IIQQQII6I", 0x6D697368, 1, 0, total_sectors, 0, 2056, 0xFFFFFFFF, 0, 0, 0, 0, 0, 0)
        + cksum_empty
        + struct.pack(">I", len(runs))
    )
    mish_runs = b"".join(struct.pack(">IIQQQQ", *r) for r in runs)
    mish_b64 = base64.b64encode(mish_hdr + mish_runs).decode("ascii")

    xml_bytes = (
        '<?xml version="1.0" encoding="UTF-8"?>\n'
        '<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">\n'
        '<plist version="1.0">\n'
        "<dict>\n"
        "\t<key>resource-fork</key>\n"
        "\t<dict>\n"
        "\t\t<key>blkx</key>\n"
        "\t\t<array>\n"
        "\t\t\t<dict>\n"
        "\t\t\t\t<key>Attributes</key>\n"
        "\t\t\t\t<string>0x0050</string>\n"
        "\t\t\t\t<key>Data</key>\n"
        f"\t\t\t\t<data>{mish_b64}</data>\n"
        "\t\t\t\t<key>ID</key>\n"
        "\t\t\t\t<string>-1</string>\n"
        "\t\t\t\t<key>Name</key>\n"
        "\t\t\t\t<string>whole disk (Apple_HFS : 0)</string>\n"
        "\t\t\t</dict>\n"
        "\t\t</array>\n"
        "\t</dict>\n"
        "</dict>\n"
        "</plist>\n"
    ).encode("utf-8")

    koly = (
        struct.pack(">4sIIIQQQQQII16s", b"koly", 4, 512, 1, 0, 0, len(comp_data), 0, 0, 1, 1, uuid.uuid4().bytes)
        + cksum_empty
        + struct.pack(">QQ120s", len(comp_data), len(xml_bytes), b"\x00" * 120)
        + cksum_empty
        + struct.pack(">IQ12s", 1, total_sectors, b"\x00" * 12)
    )
    with open(out_dmg_path, "wb") as out:
        out.write(comp_data)
        out.write(xml_bytes)
        out.write(koly)
    print(f"Built UDIF UDZO .dmg {out_dmg_path} ({os.path.getsize(out_dmg_path)} B)")


def main() -> None:
    if len(sys.argv) >= 4 and sys.argv[1] == "--icons":
        build_icons(sys.argv[2], sys.argv[3])
    elif len(sys.argv) >= 5 and sys.argv[1] == "--lipo":
        build_universal_macho(sys.argv[2], sys.argv[3], sys.argv[4])
    elif len(sys.argv) >= 4 and sys.argv[1] == "--udzo":
        build_udzo_dmg(sys.argv[2], sys.argv[3])
    else:
        raise SystemExit("Invalid args")


if __name__ == "__main__":
    main()
