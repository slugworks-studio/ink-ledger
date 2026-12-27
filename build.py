#!/usr/bin/env python3
"""Builds <app>_<platform>.deb for both TerraMaster architectures.

    python3 build.py            release build, needs packaging/publisher.json filled in
    python3 build.py --draft    test build with placeholder names

The app's own facts are in app.json, its store texts in texts.json.
"""
import bz2, io, json, os, re, shutil, subprocess, sys, tarfile, tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent
sys.path.insert(0, str(ROOT / "tools"))
import check

PLATFORMS = {"x86_64": ("amd64", "amd64"), "aarch64": ("arm64", "arm64")}  # GOARCH, Debian name
EPOCH = 1798243200  # fixed file times, so the same source gives the same package
KEPT = ("LICENSE", "CREDITS.md", "PRIVACY.md")


def publisher(app, draft):
    who = json.loads((ROOT / "packaging/publisher.json").read_text("utf-8"))
    if draft:
        who = {"publisher": who["publisher"] or "Draft", "contact": who["contact"] or "draft@example.com",
               "repository": who["repository"] or f"https://example.com/{app}"}
    missing = [k for k, v in who.items() if not v.strip()]
    if missing:
        sys.exit(f"packaging/publisher.json: fill in {', '.join(missing)}, or build with --draft")
    return who


def config(app, who, platform):
    return {"id": app["id"], "icon": f"/images/icons/{app['id']}.svg", "publisher": who["publisher"], "exec": True,
            "version": app["version"], "beta": False, "low_version": "7.0", "category": app["category"], "relation": [],
            "platform": platform, "help": who["repository"].rstrip("/") + "#readme", "official": who["repository"].rstrip("/"),
            "application_type": "deb", "system_id": app["id"], "package": app["id"], "user": app["id"], "path": f"/{app['id']}/",
            "type": "iframe", "resize": True, "maxmin": True, "width": app["width"], "height": app["height"], "allow_open_in_mobile": False}


def lang_file(texts, auth):
    out = []
    for code, t in texts.items():
        for value in (t["name"], t["text"], t["notice"], auth):
            if '"' in value or "\n" in value:
                sys.exit(f"texts.json {code}: no straight double quotes or line breaks")
        out.append(f'[{code}]\nname = "{t["name"]}"\nauth = "{auth}"\ndescript = "{t["text"]}"\nrelease_note = ""\nimportant = "{t["notice"]}"\n')
    return "\n".join(out)


def web_archive(folder):
    raw = io.BytesIO()
    with tarfile.open(fileobj=raw, mode="w", format=tarfile.GNU_FORMAT) as tar:
        for f in sorted(folder.iterdir()):
            info, data = tarfile.TarInfo(f.name), f.read_bytes()
            info.size, info.mode, info.mtime = len(data), 0o644, EPOCH
            tar.addfile(info, io.BytesIO(data))
    return bz2.compress(raw.getvalue())


def build(app, texts, platform, who, out):
    goarch, debarch = PLATFORMS[platform]
    caps = "".join(f"# {c['why']}\nAmbientCapabilities={c['name']}\n" for c in app.get("capabilities", []))
    names = " ".join(c["name"] for c in app.get("capabilities", []))
    fill = {"@APP@": app["id"], "@NAME@": app["name"], "@SUMMARY@": app["summary"], "@PUBLISHER@": who["publisher"], "@CONTACT@": who["contact"],
            "@REPOSITORY@": who["repository"].rstrip("/"), "@VERSION@": app["version"], "@ARCH@": debarch,
            "@ABOUT@": "\n".join(" " + (line or ".") for line in app["about"]), "@CAPS@": f"{caps}CapabilityBoundingSet={names}\n"}

    def filled(text):
        return re.sub(r"@[A-Z]+@", lambda m: str(fill.get(m[0], m[0])), text)

    with tempfile.TemporaryDirectory() as tmp:
        src, pkg = Path(tmp, "src"), Path(tmp, "pkg")
        shutil.copytree(ROOT, src, ignore=shutil.ignore_patterns("dist", "docs", "node_modules", ".git", "*_test.go", "testdata"))
        for f in (src / "webui").iterdir():
            if f.suffix in (".html", ".js", ".css"):
                f.write_text(filled(f.read_text("utf-8")), "utf-8")
        home = pkg / "usr/local" / app["id"]
        for d in ("bin", "init.d", "images/icons"):
            (home / d).mkdir(parents=True)
        module = re.search(r"^module (\S+)", (ROOT / "go.mod").read_text(), re.M)[1]
        subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-ldflags", f"-s -w -buildid= -X {module}/tos.Version={app['version']}",
                        "-o", str(home / "bin" / app["id"]), "."], cwd=src, check=True,
                       env={**os.environ, "CGO_ENABLED": "0", "GOOS": "linux", "GOARCH": goarch})
        (home / "config.ini").write_text(json.dumps(config(app, who, platform), ensure_ascii=False, indent=2) + "\n", "utf-8")
        (home / f"{app['id']}.lang").write_text(lang_file(texts, who["publisher"]), "utf-8")
        (home / "webui.bz2").write_bytes(web_archive(src / "webui"))
        shutil.copyfile(ROOT / "packaging/icon.svg", home / f"images/icons/{app['id']}.svg")
        (home / f"init.d/{app['id']}.service").write_text(filled((ROOT / "packaging/app.service").read_text("utf-8")), "utf-8")
        for f in KEPT:
            (home / f).write_text(filled((ROOT / f).read_text("utf-8")), "utf-8")
        fill["@SIZE@"] = sum(f.stat().st_size for f in home.rglob("*") if f.is_file()) // 1024 + 1
        (pkg / "DEBIAN").mkdir()
        for f in ("control", "postinst", "prerm", "postrm"):
            (pkg / "DEBIAN" / f).write_text(filled((ROOT / "packaging/DEBIAN" / f).read_text("utf-8")), "utf-8")
        for f in [pkg, *pkg.rglob("*")]:
            run = f.is_dir() or f.parent.name == "bin" or f.name in ("postinst", "prerm", "postrm")
            f.chmod(0o755 if run else 0o644)
            os.utime(f, (EPOCH, EPOCH))
        out.mkdir(exist_ok=True)
        deb = out / f"{app['id']}_{platform}.deb"
        subprocess.run(["dpkg-deb", "--root-owner-group", "-Zxz", "--build", str(pkg), str(deb)], check=True,
                       stdout=subprocess.DEVNULL, env={**os.environ, "SOURCE_DATE_EPOCH": str(EPOCH)})
    return deb


if __name__ == "__main__":
    app = json.loads((ROOT / "app.json").read_text("utf-8"))
    texts = json.loads((ROOT / "texts.json").read_text("utf-8"))
    who = publisher(app["id"], "--draft" in sys.argv)
    bad = False
    for platform in PLATFORMS:
        deb = build(app, texts, platform, who, ROOT / "dist")
        problems = check.package(deb, platform)
        print(f"{deb.name}: {deb.stat().st_size / 1e6:.1f} MB, {'; '.join(problems) if problems else 'all checks passed'}")
        bad = bad or bool(problems)
    sys.exit(bad)
