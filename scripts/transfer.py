"""在受信任的同架构主机之间迁移 PageHub。仅在宿主机平台锁内访问现有安装。"""
import argparse
import hashlib
import json
import os
import platform
import re
import shutil
import sqlite3
import subprocess
import tarfile
import tempfile
from contextlib import ExitStack
from pathlib import Path, PurePosixPath

from portal_snapshot import database_check, portal_images

IMAGE = re.compile(r"sha256:[0-9a-f]{64}")
NAME = re.compile(r"[a-zA-Z0-9][a-zA-Z0-9_.-]*")
ADMIN = Path("/etc/pagehub/pagehub.yaml")


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


def read_json(file):
    return json.loads(file.read_text(encoding="utf-8"))


def docker(*args, **kwargs):
    env = {key: os.environ[key] for key in ("PATH", "HOME", "DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_CONFIG") if key in os.environ}
    result = subprocess.run(["docker", *args], env=env, check=True, **kwargs)
    return result.stdout


def query(*args):
    return docker(*args, stdout=subprocess.PIPE, text=True).strip()


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def lock(stack, path):
    import fcntl
    path.parent.mkdir(mode=0o750, parents=True, exist_ok=True)
    fd = os.open(path, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o640)
    handle = stack.enter_context(os.fdopen(fd, "r+"))
    if path.name == "settings.lock":
        owner = path.parent.stat()
        # 仅调整新建锁，避免下次由 Manager 写入展示配置时权限不足。
        if os.fstat(handle.fileno()).st_uid == 0:
            os.fchown(handle.fileno(), owner.st_uid, owner.st_gid)
    fcntl.flock(handle, fcntl.LOCK_EX | fcntl.LOCK_NB)


def files_for_app(root, record):
    app_id = record["manifest"]["id"]
    require(re.fullmatch(r"[a-z][a-z0-9-]{1,47}", app_id), "登记 ID 无效")
    require(re.fullmatch(r"[0-9a-f]{64}", record["digest"]), "登记摘要无效")
    directory = Path("apps", app_id, "releases", record["digest"])
    require(str(PurePosixPath(root, directory.as_posix())) == record["directory"], "登记目录与原安装路径不一致")
    yield directory
    if record.get("static_restore"):
        require(re.fullmatch(r"restore-[0-9]+", record["static_restore"]), "静态恢复路径无效")
        yield Path("apps", app_id, "restores", record["static_restore"])


def inventory(base, root, records):
    """只跟随登记的发行版本和回滚引用，不遍历其他工程或 Docker 资源。"""
    runtime = dict(line.split("=", 1) for line in (base / "current/runtime.env").read_text().splitlines() if line)
    images = {runtime["PAGEHUB_CADDY_IMAGE"], runtime["PAGEHUB_PORTAL_IMAGE"]}
    paths, projects, volumes = set(), set(), {}
    for app in records:
        active = app
        while active:
            directories = list(files_for_app(root, active))
            paths.update(directories)
            for path in directories:
                require((base / path).is_dir(), "缺少应用版本或静态恢复目录")
            folder = base / directories[0]
            require((folder / "app.yaml").is_file(), "缺少应用发行文件")
            if active["manifest"]["kind"] in ("image", "compose"):
                project = active["project"]
                require(NAME.fullmatch(project) and project not in ("pagehub-gateway", "pagehub-portal"), "非法工程名")
                services = read_json(folder / "pagehub.runtime.json")
                images.update(s["image"] for s in services["services"].values())
                if active is app:
                    require(project not in projects, "应用工程名重复")
                    projects.add(project)
                    for key, spec in (services.get("volumes") or {}).items():
                        name = (spec or {}).get("name", project + "_" + key)
                        require(NAME.fullmatch(name) and name.startswith(project + "_") and NAME.fullmatch(key), "卷名越界")
                        require(name not in volumes, "多个应用共用卷，需独立迁移")
                        volumes[name] = [project, key]
            active = active.get("previous")
    require(all(IMAGE.fullmatch(image) for image in images), "运行镜像没有固定到 ID")
    return paths, {
        "caddy": runtime["PAGEHUB_CADDY_IMAGE"],
        "images": sorted(images), "projects": sorted(projects), "volumes": volumes,
    }


def check_member(item):
    path = PurePosixPath(item.name)
    require(not path.is_absolute() and ".." not in path.parts and "\\" not in item.name
            and (item.isfile() or item.isdir()) and not item.issparse(), "归档含越界路径、链接或特殊文件")
    return path


def check_volume(file):
    with tarfile.open(file, "r:") as volume:
        size = os.fstat(volume.fileobj.fileno()).st_size
        for entry in volume:
            check_member(entry)
            require(entry.offset_data + entry.size <= size, "数据卷归档损坏")
        # tarfile 遇到第一个空块或文件末尾就结束。卷导出必须写完两个结束块，之后只允许填充。
        require(size % tarfile.BLOCKSIZE == 0 and size - volume.offset >= 2 * tarfile.BLOCKSIZE,
                "数据卷归档缺少完整结束标记")
        volume.fileobj.seek(volume.offset)
        while tail := volume.fileobj.read(65536):
            require(not tail.strip(b"\0"), "数据卷归档尾部无效")


def volume_tar(inventory, name, file, restore=False):
    mount = "type=volume,src=" + name + ",dst=/volume,volume-nocopy" + ("" if restore else ",readonly")
    args = ["run", "--rm", "-i", "--pull", "never", "--network", "none", "--read-only",
            "--security-opt", "no-new-privileges:true", "--mount", mount, "--entrypoint", "tar",
            inventory["caddy"], "-C", "/volume"]
    if restore:
        with file.open("rb") as stream:
            docker(*args, "-xpf", "-", stdin=stream)
    else:
        with file.open("xb") as stream:
            docker(*args, "-cpf", "-", ".", stdout=stream)


def snapshot_volumes(stage, info):
    running = set()
    for name, (project, key) in info["volumes"].items():
        volume = json.loads(query("volume", "inspect", name))[0]
        labels = volume.get("Labels") or {}
        require(volume["Driver"] == "local" and not volume.get("Options")
                and labels.get("com.docker.compose.project") == project
                and labels.get("com.docker.compose.volume") == key, "卷归属不符或不是本机具名卷")
        for cid in query("ps", "-aq", "--no-trunc", "--filter", "volume=" + name).split():
            container = json.loads(query("inspect", cid))[0]
            require(container["Config"]["Labels"].get("com.docker.compose.project") == project,
                    "卷存在其他工程的使用者")
            state = container["State"]["Status"]
            require(state in ("running", "exited", "created"), "容器状态不稳定，无法安全停写")
            if state == "running":
                running.add(cid)
    # 即使停机命令只完成了一部分，仍尝试启动所有原本运行的容器。
    try:
        if running:
            docker("stop", "--time", "60", *sorted(running))
        for name in info["volumes"]:
            require(not query("ps", "-q", "--filter", "volume=" + name), "卷仍在写入")
            volume_tar(info, name, stage / (name + ".tar"))
    finally:
        if running:
            docker("start", *sorted(running))
    for name in info["volumes"]:
        check_volume(stage / (name + ".tar"))


def certificate_snapshot(root):
    # 自动续期使用 CertMagic 自己的锁，平台锁不能阻止证书和密钥分次落盘。
    storage = root / "state/https/caddy"
    require(storage.resolve() == storage, "证书目录包含链接")
    require(not any((storage / "locks").glob("issue_cert_*.lock")), "证书正在签发或续期，请稍后重试迁移")
    files = {}
    for directory in (storage / "acme", storage / "certificates"):
        require(not directory.is_symlink(), "证书目录包含链接")
        for path in directory.rglob("*"):
            require(not path.is_symlink(), "证书材料包含链接")
            if path.is_file():
                files[path] = digest(path)
    return files


def bundle(root, output, stage, canonical):
    origin = root.as_posix()
    registry = root / "config/apps.yaml"
    snapshot = registry.read_bytes()
    records = json.loads(snapshot)["apps"] or []
    with ExitStack() as locks:
        for app in sorted(records, key=lambda item: item["manifest"]["id"]):
            list(files_for_app(origin, app))
            lock(locks, root / "state/locks" / (app["manifest"]["id"] + ".lock"))
        lock(locks, root / "state/routes.lock")
        lock(locks, root / "state/portal/settings.lock")
        require(registry.read_bytes() == snapshot, "应用登记已变化，请重试")
        portal_images(root / "state/portal")
        paths, info = inventory(root, origin, records)
        # 在停写前排除证书与数据库故障，打包结束前仍须复核证书材料。
        certificates = certificate_snapshot(root)
        database = root / "state/social/messages.db"
        require(database.is_file() and not database.is_symlink() and database.stat().st_size, "原弹幕库缺失或无效")
        subprocess.run([root / "current/bin/pagehub-social", "backup", stage / "messages.db"], check=True)
        database_check(stage / "messages.db")
        info.update(version=1, root=origin, machine=platform.machine(), canonical=bool(canonical))
        (stage / "transfer.json").write_text(json.dumps(info), encoding="utf-8")
        docker("image", "save", "--output", str(stage / "images.tar"), *info["images"])
        snapshot_volumes(stage, info)

        def safe(item):
            if item.name == "secrets/admin.token":
                return None
            check_member(item)
            if item.name.endswith((".lock", ".tmp")) and item.name.startswith("state/"):
                return None
            return item

        with tarfile.open(output, "w") as archive:
            def add(source, name):
                require(not source.is_symlink(), "禁止打包符号链接")
                archive.add(source, arcname=name, filter=safe)
            release = (root / "current").resolve(strict=True)
            require(release.parent == root / "releases", "当前版本路径不合法")
            add(release, "current")
            for relative in ["config", "secrets", "state/portal", "state/offline", "state/install-state.json"]:
                add(root / relative, relative)
            # 只迁移 CertMagic 的账户和证书，不复制活动套接字、锁及 OCSP 缓存。
            for relative in ["state/https/caddy/acme", "state/https/caddy/certificates"]:
                source = root / relative
                if source.is_dir():
                    add(source, relative)
            require(certificates == certificate_snapshot(root), "迁移期间证书发生变化，请重试")
            for path in sorted(paths):
                require((root / path).resolve() == root / path, "发行路径包含链接")
                add(root / path, path.as_posix())
            for relative in ["state/desired-config.sha256", "state/versions.json"]:
                if (root / relative).exists():
                    add(root / relative, relative)
            if canonical:
                add(ADMIN, "desired.yaml")
            for path in stage.iterdir():
                add(path, path.name)
        require(registry.read_bytes() == snapshot, "迁移期间登记发生变化")


def export(root, output):
    require(not output.exists() and not output.is_symlink(), "输出文件已存在")
    require(not output.resolve().is_relative_to(root) or output.resolve().is_relative_to(root / "backups"),
            "请导出到安装目录以外或 backups 下")
    canonical = os.environ.get("PAGEHUB_CONFIG_FILE")
    require(not canonical or canonical == str(ADMIN), "正式配置路径异常")
    with tempfile.TemporaryDirectory(dir=output.parent, prefix=".pagehub-") as folder:
        work = Path(folder)
        (work / "stage").mkdir()
        archive = work / "bundle.tar"
        bundle(root, archive, work / "stage", canonical)
        archive.chmod(0o600)
        checksum = digest(archive)
        os.link(archive, output)
        print(f"SHA256  {checksum}  {output}")


def unpack(archive, checksum, stage):
    require(re.fullmatch(r"[0-9a-f]{64}", checksum), "请通过独立可信渠道核对源机 SHA256")
    # 先复制到 root 独占的临时文件，之后只读取已验证的同一份字节。
    with tempfile.TemporaryFile(dir=stage) as stream:
        with archive.open("rb") as source:
            shutil.copyfileobj(source, stream)
        stream.seek(0)
        require(hashlib.file_digest(stream, "sha256").hexdigest() == checksum, "迁移包摘要不匹配")
        stream.seek(0)
        seen = set()
        with tarfile.open(fileobj=stream, mode="r:") as payload:
            for item in payload:
                path = check_member(item)
                require(path.parts and path not in seen, "迁移包路径重复")
                seen.add(path)
                dest = stage / path
                if item.isdir():
                    dest.mkdir(parents=True, exist_ok=True)
                else:
                    dest.parent.mkdir(parents=True, exist_ok=True)
                    with dest.open("xb") as output, payload.extractfile(item) as source:
                        shutil.copyfileobj(source, output)
                dest.chmod(item.mode & 0o755)

    info = read_json(stage / "transfer.json")
    require(info["version"] == 1 and info["machine"] == platform.machine(), "迁移包版本或 CPU 架构不匹配")
    root = info["root"]
    require(re.fullmatch(r"(/[a-zA-Z0-9_-]+)+", root), "安装目录无效")
    require((stage / "secrets").is_dir(), "迁移包缺少 secrets 目录")
    if (stage / "current/scripts/https.sh").is_file():
        require((stage / "current/bin/pagehub-caddy").is_file(), "迁移包缺少 HTTPS 可执行文件")
    for file in ("current/bin/pagehub-runner", "current/bin/pagehub-manager", "current/bin/pagehub-social",
                 "current/scripts/entrypoint.sh", "current/runtime.env", "config/pagehub.env", "config/apps.yaml",
                 "state/install-state.json", "images.tar"):
        require((stage / file).is_file() and (stage / file).stat().st_size, "迁移包缺少 " + file)
    require(read_json(stage / "state/install-state.json")["root"] == root, "安装目录与快照不符")
    require((stage / "desired.yaml").is_file() == info["canonical"], "正式配置缺失或多余")
    database_check(stage / "messages.db")
    portal_images(stage / "state/portal")
    registry = read_json(stage / "config/apps.yaml")
    require(registry["schema_version"] == 1, "应用登记版本不匹配")
    _, calculated = inventory(stage, root, registry["apps"] or [])
    require(all(info[k] == v for k, v in calculated.items()), "镜像或卷清单与登记不一致")
    for name in info["volumes"]:
        check_volume(stage / (name + ".tar"))
    return root


def check_target(info):
    for project in ["pagehub-portal", "pagehub-gateway", *info["projects"]]:
        label = "label=com.docker.compose.project=" + project
        require(not query("ps", "-aq", "--filter", label), "目标机已有同名 Compose 容器")
        require(not query("volume", "ls", "-q", "--filter", label), "目标机已有同工程数据卷")
        require(not query("network", "ls", "-q", "--filter", label), "目标机已有同工程网络")
    require(not query("network", "ls", "-q", "--filter", "name=^pagehub-ingress$"), "目标机已有入口网络")
    existing = set(query("volume", "ls", "-q").splitlines())
    require(not existing.intersection(info["volumes"]), "目标机存在同名卷，拒绝覆盖")


def load_images_and_volumes(stage):
    info = read_json(stage / "transfer.json")
    check_target(info)
    docker("image", "load", "--input", str(stage / "images.tar"))
    docker("image", "inspect", *info["images"], stdout=subprocess.DEVNULL)
    # 创建时附带本次随机标签。Docker 对同名 create 返回成功，必须复核后再写入。
    nonce = os.urandom(16).hex()
    for name, (project, key) in info["volumes"].items():
        docker("volume", "create", "--label", "com.docker.compose.project=" + project,
               "--label", "com.docker.compose.volume=" + key, "--label", "pagehub.restore=" + nonce, name)
        volume = json.loads(query("volume", "inspect", name))[0]
        require((volume["Labels"] or {}).get("pagehub.restore") == nonce, "卷已被占用，拒绝写入")
        volume_tar(info, name, stage / (name + ".tar"), restore=True)


def main():
    parser = argparse.ArgumentParser()
    commands = parser.add_subparsers(dest="action", required=True)
    send = commands.add_parser("export")
    send.add_argument("archive", type=Path)
    receive = commands.add_parser("unpack")
    receive.add_argument("archive", type=Path)
    receive.add_argument("checksum")
    receive.add_argument("stage", type=Path)
    commands.add_parser("check").add_argument("stage", type=Path)
    load = commands.add_parser("load")
    load.add_argument("stage", type=Path)
    args = parser.parse_args()
    os.umask(0o077)
    if args.action == "export":
        export(Path(os.environ["PAGEHUB_ROOT"]), args.archive)
    elif args.action == "unpack":
        print(unpack(args.archive, args.checksum, args.stage))
    elif args.action == "check":
        check_target(read_json(args.stage / "transfer.json"))
    else:
        load_images_and_volumes(args.stage)


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, KeyError, TypeError, tarfile.TarError, sqlite3.Error, subprocess.CalledProcessError) as error:
        raise SystemExit(f"迁移失败，{error}") from None
