"""门户快照和整机迁移包共用的弹幕库与展示图片校验。"""
import hashlib
import json
import re
import sqlite3
import sys
from pathlib import Path


def database_check(path):
    if not path.is_file():
        raise ValueError("弹幕快照缺失")
    # 恢复只切换主文件。不能把依赖日志的副本当作完整的独立快照。
    for suffix in ("-wal", "-shm", "-journal"):
        sidecar = path.with_name(path.name + suffix)
        if sidecar.exists() or sidecar.is_symlink():
            raise ValueError("弹幕快照包含 SQLite 辅助文件，请重新备份")
    db = sqlite3.connect(path.resolve().as_uri() + "?mode=ro&immutable=1", uri=True)
    try:
        db.execute("PRAGMA trusted_schema=OFF")
        if db.execute("PRAGMA quick_check").fetchone() != ("ok",):
            raise ValueError("弹幕快照损坏")
        db.execute("SELECT id, content, created_at, sender_hash, visible FROM messages LIMIT 0")
        if db.execute("SELECT enabled FROM settings WHERE id=1").fetchone() not in ((0,), (1,)):
            raise ValueError("弹幕设置无效")
    finally:
        db.close()


def portal_images(portal):
    settings = portal / "ui-settings.json"
    if not settings.exists():
        return []
    value = json.loads(settings.read_text(encoding="utf-8"))
    if (not isinstance(value, dict) or type(value.get("schemaVersion")) is not int
            or value["schemaVersion"] != 1 or type(value.get("revision", 0)) is not int
            or value.get("revision", 0) < 0 or not isinstance(value.get("profile", {}), dict)
            or not isinstance(value.get("projects", []), list)):
        raise ValueError("展示配置格式无效")
    profile = value.get("profile", {})
    backgrounds = profile.get("backgroundPaths", [])
    if (not isinstance(backgrounds, list) or len(backgrounds) > 8
            or any(not isinstance(path, str) or not path for path in backgrounds)
            or len(set(backgrounds)) != len(backgrounds)):
        raise ValueError("背景图集格式无效")
    paths = [("avatar", profile.get("avatarPath", ""))]
    paths.extend(("background", path) for path in backgrounds)
    for project in value.get("projects", []):
        if not isinstance(project, dict):
            raise ValueError("展示项目格式无效")
        paths.append(("project-" + str(project.get("appId", "")), project.get("iconPath", "")))

    images = []
    prefix = "/_pagehub/api/portal/images/"
    for slot, path in paths:
        if not isinstance(path, str):
            raise ValueError("展示图片路径无效")
        if not path.startswith(prefix):
            continue
        name = path[len(prefix):]
        match = re.fullmatch(r"(avatar|background|project-[a-z][a-z0-9-]{1,47})-([a-f0-9]{64})\.png", name)
        file = portal / "images" / name
        if not match or match[1] != slot or file.is_symlink() or not file.is_file():
            raise ValueError("展示图片缺失或用途不符")
        with file.open("rb") as stream:
            if hashlib.file_digest(stream, "sha256").hexdigest() != match[2]:
                raise ValueError("展示图片内容不符")
        images.append(name)
    return images


if __name__ == "__main__":
    try:
        root = Path(sys.argv[1])
        database_check(root / "messages.db")
        names = portal_images(root / "portal")
        if sys.argv[2]:
            Path(sys.argv[2]).write_text("".join(name + "\n" for name in names), encoding="ascii")
    except (ValueError, OSError, sqlite3.Error) as error:
        raise SystemExit(f"门户快照校验失败，{error}") from None
