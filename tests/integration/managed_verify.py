"""通过真实 Runner、Docker 和网关验证托管事务，Git 源使用隔离夹具。"""
import json
import os
from pathlib import Path
import subprocess
import shutil
import tempfile
import time
import urllib.error
import urllib.request
import http.cookiejar


root = Path(os.environ["PAGEHUB_ROOT"])
runner = root / "current/bin/pagehub-runner"
origin = "http://127.0.0.1:" + os.environ["PAGEHUB_GATEWAY_PORT"]
fixture = Path(tempfile.mkdtemp(prefix="pagehub-managed-fixture-"))
state = fixture / "versions.json"
state.write_text(json.dumps({"static": "a" * 40, "service": "c" * 40}))
wrapper = fixture / "git"
wrapper.write_text("""#!/usr/bin/python3
import json, pathlib, sys, zipfile
base = pathlib.Path(%r)
args = sys.argv[1:]
versions = json.loads((base / 'versions.json').read_text())
if args[0] == 'ls-remote':
    kind = pathlib.PurePosixPath(args[-2]).stem
    print(versions[kind] + '\\t' + args[-1])
elif args[0] == 'init':
    pathlib.Path(args[-1]).mkdir(parents=True)
elif args[0] == 'archive':
    output = next(arg.split('=', 1)[1] for arg in args if arg.startswith('--output='))
    commit = args[args.index('--format=zip') + 2]
    source = base / commit
    with zipfile.ZipFile(output, 'w', zipfile.ZIP_DEFLATED) as archive:
        for file in source.rglob('*'):
            if file.is_file(): archive.write(file, file.relative_to(source))
elif args[0] not in ('fetch', 'cat-file'):
    raise SystemExit('unexpected git command')
""" % str(fixture))
wrapper.chmod(0o755)
environment = {**os.environ, "PATH": str(fixture) + ":" + os.environ["PATH"]}


def run(*args, expected=True, input=None):
    result = subprocess.run([str(runner), *args], env=environment, text=True,
                            stdout=subprocess.PIPE, stderr=subprocess.PIPE, input=input, timeout=240)
    if expected and result.returncode:
        raise AssertionError(result.stderr)
    if not expected and result.returncode == 0:
        raise AssertionError("操作应失败")
    return result.stdout if expected else result.stderr


def docker(*args):
    return subprocess.check_output(["docker", *args], text=True, timeout=180).strip()


def status_code(path):
    try:
        return urllib.request.urlopen(origin + path, timeout=5).status
    except urllib.error.HTTPError as error:
        return error.code


def wait_service_ready():
    for _ in range(30):
        if status_code("/managed-service/health") == 200:
            return
        time.sleep(1)
    raise AssertionError("服务公开入口未恢复")


for commit, text in [("a" * 40, "managed-v1"), ("b" * 40, "managed-v2")]:
    directory = fixture / commit / "dist"
    directory.mkdir(parents=True)
    (directory / "home.html").write_text("<!doctype html><title>Site</title>" + text)

# Git 命令只读取本地生成的测试版本。构建沿用测试环境的网关基础镜像。
config = {
    "schema_version": 1,
    "approved_repositories": ["https://github.com/example-org/static.git", "https://github.com/example-org/service.git"],
    "platform": {"name": "PageHub", "repository": "https://github.com/double-cloth-studio/PageHub.git",
                 "branch": "main", "root": str(root), "source_dir": str(root / "sources/pagehub"),
                 "public_origin": "https://example.test:63445", "gateway": {"bind": "127.0.0.1", "port": int(os.environ["PAGEHUB_GATEWAY_PORT"])},
                 "admin": {"bind": "127.0.0.1", "port": 8091},
                 "tunnel": {"provider": "sakurafrp", "mode": "external", "local_target": origin.removeprefix("http://")}},
    "apps": [{"id": "managed-site", "name": "Managed Site", "enabled": True, "path": "/managed-site/",
              "source": {"type": "git", "repository": "https://github.com/example-org/static.git", "branch": "main"},
              "deployment": {"driver": "managed-static", "publish": {"source_file": "dist/home.html", "target_file": "index.html"}, "route_mode": "strip_prefix"},
              "persistence": {"kind": "none"}, "startup": "always"}]
}
file = fixture / "pagehub.json"


def apply():
    file.write_text(json.dumps(config))
    review = json.loads(run("desired", "plan", "-c", str(file)))
    run("desired", "apply", "-c", str(file), "--approved-plan", review["sha256"])


def record(app_id):
    return next(app for app in json.loads((root / "config/apps.yaml").read_text())["apps"]
                if app["manifest"]["id"] == app_id)


apply()
first = record("managed-site")
assert first["managed"]["commit"] == "a" * 40
catalog = json.load(urllib.request.urlopen(origin + "/_pagehub/api/apps"))
entry = next(app for app in catalog if app["id"] == "managed-site")
assert entry["displayReady"] and not entry["offlineReady"]
apply()
assert record("managed-site")["digest"] == first["digest"]
run("app", "stop", "managed-site")
assert status_code("/managed-site/") == 503
run("app", "start", "managed-site")
assert status_code("/managed-site/") == 200
state.write_text(json.dumps({"static": "b" * 40, "service": "c" * 40}))
review = json.loads(run("desired", "update", "managed-site", "--check"))
run("desired", "update", "managed-site", "--approved-plan", review["sha256"])
assert record("managed-site")["managed"]["commit"] == "b" * 40
run("rollback", "managed-site")
assert record("managed-site")["managed"]["commit"] == "a" * 40

image = os.environ["PAGEHUB_CADDY_IMAGE"]
source = fixture / ("c" * 40)
source.mkdir()
dockerfile = f'FROM {image}\nARG VCS_REF\nLABEL org.opencontainers.image.revision="$VCS_REF"\nCOPY serve.sh /serve.sh\nCMD ["sh", "/serve.sh"]\n'
(source / "Dockerfile").write_text(dockerfile)
(source / "serve.sh").write_text("""set -eu
mkdir -p /store/public
test -s /store/marker || cat /proc/sys/kernel/random/uuid > /store/marker
test -f /store/public/items.json || echo '[]' > /store/public/items.json
echo ready > /store/public/health
exec caddy file-server --listen :8123 --root /store/public
""")
(source / "compose.yaml").write_text(json.dumps({
    "services": {"web": {"build": ".", "init": True, "volumes": ["files:/store"],
                         "environment": {"BASE_PATH": "${PAGEHUB_BASE_PATH}"},
                         "security_opt": ["no-new-privileges:true"], "cap_drop": ["NET_RAW"],
                         "stop_grace_period": "8s",
                         "healthcheck": {"test": ["CMD", "wget", "-qO-", "http://127.0.0.1:8123/health"],
                                         "interval": "2s", "timeout": "2s", "retries": 5}}},
    "volumes": {"files": {}}
}))
(source / "compose.build.yaml").write_text(json.dumps({
    "services": {"web": {"build": {"context": ".", "args": {"VCS_REF": "${VCS_REF}"}}}}
}))
config["apps"].append({
    "id": "managed-service", "name": "测试服务", "enabled": True, "path": "/managed-service/",
    "source": {"type": "git", "repository": "https://github.com/example-org/service.git", "branch": "main"},
    "deployment": {"driver": "managed-compose", "project": "team-managed-test",
                   "compose_files": ["compose.yaml", "compose.build.yaml"], "service": "web",
                   "upstream_port": 8123, "health_path": "/health",
                   "ingress_alias": "managed-service", "route_mode": "strip_prefix"},
    "persistence": {"kind": "compose-volume", "volume": "files", "mount": "/store",
                    "backup_driver": "volume", "retain_on_uninstall": True},
    "startup": "always",
})


def volume_digest():
    return docker("run", "--rm", "--network", "none", "-v", "team-managed-test_files:/store:ro",
                  image, "sha256sum", "/store/marker", "/store/public/items.json")


apply()
service = record("managed-service")
assert service["project"] == "team-managed-test"
revision_format = '{{index .Config.Labels "org.opencontainers.image.revision"}}'
assert docker("image", "inspect", service["managed"]["image"], "--format", revision_format) == service["managed"]["commit"]
assert status_code("/managed-service/health") == 200
with urllib.request.urlopen(origin + "/managed-service/items.json") as response:
    assert json.load(response) == []
# 来源标签错误时在停写前拒绝候选版本。
mismatch = fixture / ("f" * 40)
shutil.copytree(source, mismatch)
(mismatch / "Dockerfile").write_text(dockerfile + 'LABEL org.opencontainers.image.revision="unknown"\n')
state.write_text(json.dumps({"static": "b" * 40, "service": "f" * 40}))
review = json.loads(run("desired", "update", "managed-service", "--check"))
rejected = run("desired", "update", "managed-service", "--approved-plan", review["sha256"], expected=False)
assert "revision 标签" in rejected, rejected
assert record("managed-service")["digest"] == service["digest"] and status_code("/managed-service/health") == 200
baseline = volume_digest()
backup = run("backup", "managed-service").strip()
run("backup", "verify", "managed-service", backup)
for action in ["stop", "start", "restart"]:
    run("app", action, "managed-service")
assert baseline == volume_digest()

# 通过真实 Manager/Runner 异步 API 执行卷备份。
password = "managed-integration-password"
subprocess.run([str(root / "current/bin/pagehub-manager"), "set-password"], input=password + "\n", text=True, check=True, stdout=subprocess.PIPE)
browser = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
csrf = ""
def admin(path, body=None):
    headers = {"X-CSRF-Token": csrf, "Content-Type": "application/json"}
    payload = json.dumps(body).encode() if body is not None else None
    request = urllib.request.Request("http://127.0.0.1:8091/admin/api/" + path, payload, headers)
    return json.load(browser.open(request, timeout=30))
csrf = admin("session", {"password": password})["csrf"]
job = admin("apps/managed-service/backup", {"confirm_id": "managed-service", "password": password})
deadline = time.monotonic() + 120
while job["state"] in ("queued", "running"):
    assert time.monotonic() < deadline, "异步备份超时"
    time.sleep(1)
    job = admin("jobs/" + job["id"])
assert job["state"] == "succeeded", job
assert job["result"]["backup"]
assert password not in json.dumps(job)

# 确认恢复会替换实际被修改的卷内容。
run("app", "stop", "managed-service")
docker("run", "--rm", "--network", "none", "-v", "team-managed-test_files:/store", image, "sh", "-ec",
       "echo changed >/store/marker; echo '[1]' >/store/public/items.json")
assert volume_digest() != baseline
run("restore", "managed-service", backup, input="managed-service\nRESTORE\n")
assert baseline == volume_digest()
run("app", "start", "managed-service")

upgraded = fixture / ("d" * 40)
shutil.copytree(source, upgraded)
(upgraded / "Dockerfile").write_text(dockerfile + "LABEL pagehub.test.version=2\n")
state.write_text(json.dumps({"static": "b" * 40, "service": "d" * 40}))
review = json.loads(run("desired", "update", "managed-service", "--check"))
# 模拟备份目标不可创建，原服务应恢复服务，同一计划可以重试。
backup_root = Path(backup).parent
saved_backups = backup_root.with_name("saved-service-backups")
backup_root.rename(saved_backups)
try:
    backup_root.touch()
    rejected = run("desired", "update", "managed-service", "--approved-plan", review["sha256"], expected=False)
    assert "升级前卷备份失败" in rejected, rejected
    assert record("managed-service")["digest"] == service["digest"]
    wait_service_ready()
finally:
    backup_root.unlink(missing_ok=True)
    saved_backups.rename(backup_root)
run("desired", "update", "managed-service", "--approved-plan", review["sha256"])
current = record("managed-service")
assert current["managed"]["commit"] == "d" * 40
assert current["managed"]["image"] != service["managed"]["image"]
run("rollback", "managed-service")
assert record("managed-service")["managed"]["commit"] == "c" * 40
run("rollback", "managed-service")
assert record("managed-service")["managed"]["commit"] == "d" * 40
# 停用状态下往返切换仍要核对实际容器镜像，不能只更新登记。
run("app", "stop", "managed-service")
run("rollback", "managed-service")
assert record("managed-service")["managed"]["commit"] == "c" * 40
stopped = docker("compose", "--project-name", service["project"], "-f", str(Path(service["directory"], "pagehub.runtime.json")), "ps", "--all", "-q", "web")
container = json.loads(docker("inspect", stopped))[0]
assert not container["State"]["Running"] and container["Image"] == service["managed"]["image"]
run("rollback", "managed-service")
assert record("managed-service")["managed"]["commit"] == "d" * 40
run("app", "start", "managed-service")
wait_service_ready()

broken = fixture / ("e" * 40)
shutil.copytree(upgraded, broken)
(broken / "serve.sh").write_text("echo invalid >/store/marker\nexit 1\n")
state.write_text(json.dumps({"static": "b" * 40, "service": "e" * 40}))
review = json.loads(run("desired", "update", "managed-service", "--check"))
run("desired", "update", "managed-service", "--approved-plan", review["sha256"], expected=False)
assert record("managed-service")["managed"]["commit"] == "d" * 40
wait_service_ready()
assert baseline == volume_digest()
run("desired", "uninstall", "managed-service")
docker("volume", "inspect", "team-managed-test_files")
assert Path(backup, "receipt.json").exists()
assert Path(backup, "team-managed-test_files.tar.gz").is_file()

# 重新接管保留数据的独立工程，审批摘要绑定真实原镜像和卷。
independent = ("compose", "--project-name", "team-managed-test", "-f", str(Path(current["directory"], "pagehub.runtime.json")))
docker(*independent, "up", "-d", "--no-build", "--pull", "never")
previous_registry = (root / "config/apps.yaml").read_bytes()
previous_routes = (root / "gateway/Caddyfile").read_bytes()
adoption_commit = "1" * 40
failed_adoption = fixture / adoption_commit
shutil.copytree(source, failed_adoption)
(failed_adoption / "Dockerfile").write_text(dockerfile + 'ENTRYPOINT ["/missing-adoption-entrypoint"]\n')
# 让 OCI 直接执行缺失的入口，避免等待 init 进程退出后的健康超时。
(failed_adoption / "compose.build.yaml").write_text(json.dumps({"services": {"web": {
    "init": False, "build": {"context": ".", "args": {"VCS_REF": '${VCS_REF:-unknown}'}}}}}))
state.write_text(json.dumps({"static": "b" * 40, "service": adoption_commit}))
original = json.loads(docker("inspect", docker(*independent, "ps", "-q", "web")))[0]
for running in (True, False):
    if not running:
        docker(*independent, "stop", "web")
    before_id = docker("inspect", "--format", "{{.Id}}", docker(*independent, "ps", "--all", "-q", "web"))
    review = json.loads(run("desired", "plan", "--adopt", "-c", str(file)))
    assert next(change for change in review["plan"]["changes"] if change["id"] == "managed-service")["target_commit"] == adoption_commit
    run("desired", "apply", "--adopt", "-c", str(file), "--approved-plan", review["sha256"], expected=False)
    assert (root / "config/apps.yaml").read_bytes() == previous_registry
    assert (root / "gateway/Caddyfile").read_bytes() == previous_routes
    recovered = json.loads(docker("inspect", docker(*independent, "ps", "--all", "-q", "web")))[0]
    assert recovered["Id"] != before_id, "演练未触发容器切换"
    assert recovered["State"]["Running"] == running and recovered["Image"] == original["Image"]
    assert recovered["Mounts"][0]["Name"] == "team-managed-test_files"
    for key in ("Init", "CapDrop", "SecurityOpt", "LogConfig"):
        assert recovered["HostConfig"][key] == original["HostConfig"][key], key
    assert recovered["Config"].get("Healthcheck") == original["Config"].get("Healthcheck")
    assert recovered["Config"].get("StopTimeout") == original["Config"].get("StopTimeout")
    assert baseline == volume_digest()
state.write_text(json.dumps({"static": "b" * 40, "service": "d" * 40}))
review = json.loads(run("desired", "plan", "--adopt", "-c", str(file)))
run("desired", "apply", "--adopt", "-c", str(file), "--approved-plan", review["sha256"])
assert record("managed-service")["project"] == "team-managed-test"
verified = run("backup", "managed-service").strip()
run("desired", "uninstall", "managed-service", "--purge-data", "--backup", verified, input="wrong\n", expected=False)
docker("volume", "inspect", "team-managed-test_files")
run("desired", "uninstall", "managed-service", "--purge-data", "--backup", verified, input="managed-service\nteam-managed-test_files\n")
assert subprocess.run(["docker", "volume", "inspect", "team-managed-test_files"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode != 0
assert Path(verified, "receipt.json").exists()

run("desired", "uninstall", "managed-site")
assert not (root / "apps/managed-site/releases").exists()
print("托管 plan/apply 幂等、静态启停、SHA 更新与回滚、默认卸载验证通过")
print("托管容器初始化、卷备份恢复、CLI/API、固定卷启停、升级回滚、健康失败数据恢复、接管与双重确认清理验证通过")
