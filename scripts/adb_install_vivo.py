#!/usr/bin/env python3
"""Install an APK via adb and automatically handle vivo/OEM USB-install dialogs (including risk checkbox)."""
import os, re, subprocess, sys, time, xml.etree.ElementTree as ET

ADB = os.environ.get("ADB", "/Volumes/MacSSD/Library/Android/sdk/platform-tools/adb")
EXACT_TARGETS = ("继续安装", "重新安装", "仍然安装", "确认安装", "安装", "允许")
CHECKBOX_HINTS = ("已了解", "我已知晓", "同意")


def sh(args, timeout=20):
    return subprocess.run([ADB] + args, capture_output=True, text=True, timeout=timeout)


def dump_nodes():
    sh(["shell", "uiautomator", "dump", "/sdcard/window_dump.xml"], timeout=15)
    raw = sh(["shell", "cat", "/sdcard/window_dump.xml"], timeout=10).stdout.strip()
    if "<hierarchy" not in raw:
        return []
    root = ET.fromstring(raw[raw.index("<"):])
    nodes = []
    for n in root.iter("node"):
        txt = n.attrib.get("text", "").strip()
        desc = n.attrib.get("content-desc", "").strip()
        clk = n.attrib.get("clickable", "false") == "true"
        chk = n.attrib.get("checked", "false") == "true"
        m = re.match(r"\[(\d+),(\d+)\]\[(\d+),(\d+)\]", n.attrib.get("bounds", ""))
        if m and (txt or desc):
            x1, y1, x2, y2 = map(int, m.groups())
            nodes.append((txt, desc, clk, chk, (x1 + x2) // 2, (y1 + y2) // 2))
    return nodes


def find_checkbox(nodes):
    for txt, desc, clk, chk, x, y in nodes:
        if not chk and any(h in txt for h in CHECKBOX_HINTS):
            return (txt, x, y)
    return None


def find_tap_target(nodes):
    for kw in EXACT_TARGETS:
        for txt, desc, clk, chk, x, y in nodes:
            if (txt == kw or desc == kw) and clk:
                return (kw, x, y)
        for txt, desc, clk, chk, x, y in nodes:
            if txt == kw or desc == kw:
                return (kw, x, y)
    return None


def main():
    if len(sys.argv) < 2:
        print("Usage: adb_install_vivo.py <apk_path>")
        sys.exit(2)
    apk = sys.argv[1]
    sh(["shell", "input", "keyevent", "KEYCODE_WAKEUP"])
    proc = subprocess.Popen([ADB, "install", "-r", "-t", apk], stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    checked_box = False
    for _ in range(20):
        if proc.poll() is not None:
            break
        time.sleep(1.5)
        if proc.poll() is not None:
            break
        nodes = dump_nodes()
        if not checked_box:
            cb = find_checkbox(nodes)
            if cb:
                print(f"[auto-check] {cb[0]} at ({cb[1]}, {cb[2]})", flush=True)
                sh(["shell", "input", "tap", str(cb[1]), str(cb[2])])
                checked_box = True
                time.sleep(0.6)
        hit = find_tap_target(nodes)
        if hit:
            print(f"[auto-tap] {hit[0]} at ({hit[1]}, {hit[2]})", flush=True)
            sh(["shell", "input", "tap", str(hit[1]), str(hit[2])])
    out, err = proc.communicate(timeout=20)
    print(out.strip(), err.strip())
    sys.exit(proc.returncode)


if __name__ == "__main__":
    main()
