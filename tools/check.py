"""Checks a package against the published TerraMaster submission rules
(agent API section 6.5 and guide chapters 4, 8 and 16)."""
import io, json, re, subprocess, sys, tarfile, bz2
import xml.etree.ElementTree as ET

FIRST14 = "zh-cn zh-hk en-us ko-kr ja-jp de-de fr-fr it-it es-es hu-hu pl-pl tr-tr ru-ru pt-pt".split()
ALL26 = FIRST14 + "cs-cz da-dk nl-nl nb-no sv-se el-gr ro-ro th-th vi-vn id-id ar-sa he-il".split()
TYPES = {"id": str, "icon": str, "publisher": str, "exec": bool, "version": str, "beta": bool, "help": str, "category": list,
         "platform": str, "application_type": str, "user": str, "system_id": str, "package": str, "path": str, "type": str}
MACHINE = {"x86_64": (62, "amd64"), "aarch64": (183, "arm64")}


def package(deb, platform):
    bad = []
    def need(ok, what):
        if not ok:
            bad.append(what)
    data = tarfile.open(fileobj=io.BytesIO(subprocess.run(["dpkg-deb", "--fsys-tarfile", str(deb)], check=True, capture_output=True).stdout))
    files = {m.name.removeprefix("./"): m for m in data.getmembers()}
    read = lambda n: data.extractfile(files[n]).read()
    field = lambda n: subprocess.run(["dpkg-deb", "-f", str(deb), n], check=True, capture_output=True, text=True).stdout.strip()
    ini = [n for n in files if re.fullmatch(r"usr/local/[^/]+/config\.ini", n)]
    if len(ini) != 1:
        return ["no config.ini under usr/local/<id>/"]
    home = ini[0].rsplit("/", 1)[0]
    app = home.rsplit("/", 1)[1]
    conf = json.loads(read(ini[0]))
    for k, t in TYPES.items():
        need(isinstance(conf.get(k), t) and conf.get(k) not in ("", []), f"config.ini {k} missing or wrong type")
    if bad:
        return bad
    need(conf["id"] == app and re.fullmatch(r"[a-z][a-z0-9-]{0,49}", app) and not app.startswith("tos"), "id")
    need(conf["platform"] == platform, "platform")
    need("open_path" not in conf and conf["type"] == "iframe" and conf["path"] == f"/{app}/", "window type")
    need(conf["icon"] == f"/images/icons/{app}.svg", "icon path")
    need(conf["user"] != "root", "user")
    need(1 <= len(conf["category"]) <= 3, "category")
    need(re.fullmatch(r"\d+(\.\d+){0,2}", conf["version"]), "version")
    need(field("Package") == conf["package"] and field("Version") == conf["version"], "control does not match config.ini")
    need(field("Architecture") == MACHINE[platform][1], "control architecture")
    for n in (f"{home}/{app}.lang", f"{home}/images/icons/{app}.svg", f"{home}/init.d/{conf['system_id']}.service", f"{home}/webui.bz2", f"{home}/bin/{app}", f"{home}/PRIVACY.md", f"{home}/LICENSE"):
        need(n in files, f"{n} missing")
    if bad:
        return bad

    text = read(f"{home}/{app}.lang")
    need(not text.startswith(b"\xef\xbb\xbf") and b"\r" not in text, "lang encoding")
    parts, now = {}, None
    for line in text.decode("utf-8").splitlines():
        if m := re.fullmatch(r"\[([a-z-]+)\]", line):
            now = parts.setdefault(m[1], {})
        elif m := re.fullmatch(r'(\w+) = "([^"]*)"', line):
            now[m[1]] = m[2]
        else:
            need(not line, f"lang line {line[:30]}")
    need(list(parts) and set(parts) >= set(ALL26), "languages " + " ".join(set(ALL26) - set(parts)))
    for code, p in parts.items():
        for k in ("name", "auth", "descript"):
            need(re.search(r"\w", p.get(k, "")), f"{code} {k}")

    svg = read(f"{home}/images/icons/{app}.svg")
    tags = [e.tag.rsplit("}", 1)[1] for e in ET.fromstring(svg).iter()]
    need(len(svg) <= 50 * 1024 and len(tags) <= 50, "icon size")
    need(not {"script", "foreignObject", "iframe", "object", "embed"} & set(tags) and b"<!DOCTYPE" not in svg and not re.search(rb"\son\w+=", svg), "icon content")
    need(b'viewBox="0 0 512 512"' in svg, "icon viewBox")

    unit = read(f"{home}/init.d/{conf['system_id']}.service").decode()
    for line in (f"User={conf['user']}", "NoNewPrivileges=true", "ProtectSystem=strict", "ProtectHome=true", "TimeoutStartSec=30", "TimeoutStopSec=10",
                 "StartLimitBurst=", "StartLimitIntervalSec=", "Group=allusers", "After=network.target tnas-mntdata.service", f"WorkingDirectory=-/usr/local/{app}"):
        need("\n" + line in unit, f"unit lacks {line}")
    need("\nPrivateTmp=" not in unit, "PrivateTmp breaks the socket")
    need("\nRestart=" not in unit, "Restart= is the platform's")

    elf = read(f"{home}/bin/{app}")[:20]
    need(elf[:5] == b"\x7fELF\x02" and int.from_bytes(elf[18:20], "little") == MACHINE[platform][0], "binary architecture")
    web = tarfile.open(fileobj=io.BytesIO(bz2.decompress(read(f"{home}/webui.bz2"))))
    names = web.getnames()
    need("index.html" in names and all("/" not in n for n in names), "webui.bz2 must be flat")
    page = web.extractfile("index.html").read().decode() + web.extractfile("app.js").read().decode()
    need(not re.search(r"@[A-Z]+@", page) and f"?v={conf['version']}" in page, "page version")
    need(not re.search(r"(src|href)=[\"']?(https?:)?//", page), "page loads something from outside")
    size = sum(m.size for m in web.getmembers())
    need(size < 3 << 20, "page too heavy")

    for m in files.values():
        need(m.uid == 0 and m.gid == 0 and not m.mode & 0o022, f"{m.name} owner or mode")
        need(m.isdir() or m.isfile(), f"{m.name} is a link")
    ctl = tarfile.open(fileobj=io.BytesIO(subprocess.run(["dpkg-deb", "--ctrl-tarfile", str(deb)], check=True, capture_output=True).stdout))
    for n in ("postinst", "prerm", "postrm"):
        s = ctl.extractfile("./" + n).read().decode()
        need(s.startswith("#!/bin/bash\nset -e\n") and ctl.getmember("./" + n).mode == 0o755, n)
        need("@" not in re.sub(r"/@apps/", "", s), f"{n} has an unfilled name")
        need(not re.search(r"\b(curl|wget|apt|apt-get|pip|useradd)\b", s), f"{n} does something the rules forbid")
    return bad


if __name__ == "__main__":
    for path in sys.argv[1:]:
        problems = package(path, "aarch64" if "aarch64" in path else "x86_64")
        print(path, "; ".join(problems) or "all checks passed")
        if problems:
            sys.exit(1)
