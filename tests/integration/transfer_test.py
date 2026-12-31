"""隔离测试迁移包，容器、隧道和生产目录均不会被访问。"""
import io
import json
import os
import sqlite3
import sys
import tarfile
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "scripts"))
import transfer


class TransferTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.tmp = Path(folder.name).resolve()
        self.root = self.tmp / "root"
        self.archive = self.tmp / "move.tar"
        self.stage = self.tmp / "unpacked"
        self.stage.mkdir()
        self.release = self.root / "releases/v1"
        self.release.mkdir(parents=True)
        self.registry = self.root / "config/apps.yaml"
        self.folder = Path("apps/demo/releases/" + "b" * 64)
        self.calls = []
        self.caddy = "sha256:" + "c" * 64
        self.image = "sha256:" + "a" * 64
        self.origin = "/srv/pagehub"
        self.labels = {"com.docker.compose.project": "pagehub-demo", "com.docker.compose.volume": "db"}
        self.record = dict(manifest={"kind": "compose", "id": "demo"}, project="pagehub-demo",
                           digest="b" * 64, directory=self.origin + "/" + self.folder.as_posix())
        self.runtime = dict(services={"web": {"image": self.image}}, volumes={"db": {"name": "pagehub-demo_db"}})
        files = {
            "config/apps.yaml": json.dumps({"schema_version": 1, "apps": [self.record]}),
            "config/pagehub.env": "PAGEHUB_ROOT=/srv/pagehub\n",
            "secrets/admin.token": "legacy",
            "secrets/admin-password.json": "fake",
            "secrets/natfrp.env": "NATFRP_TOKEN=example",
            "state/https/caddy/acme/test/users/key": "mock-account",
            "state/https/caddy/certificates/test/site.key": "mock-private",
            "state/https/caddy/locks/test.lock": "transient",
            "state/https/pagehub.sock": "transient",
            "state/install-state.json": json.dumps({"root": self.origin}),
            "state/portal/ui-settings.json": '{"schemaVersion":1,"revision":7}',
            "state/offline/demo.json": "{}",
            "state/social/messages.db": "mock",
            "state/manager/audit/private.json": "do-not-include",
            "backups/old": "do-not-include",
            self.folder / "app.yaml": "id: demo",
            self.folder / "pagehub.runtime.json": json.dumps(self.runtime),
            "releases/v1/runtime.env": f"PAGEHUB_CADDY_IMAGE={self.caddy}\nPAGEHUB_PORTAL_IMAGE={self.image}\n",
            "releases/v1/scripts/entrypoint.sh": "exit 0",
        }
        for name in ("manager", "runner", "social"):
            files["releases/v1/bin/pagehub-" + name] = "fake"
        for name, data in files.items():
            dest = self.root / name
            dest.parent.mkdir(parents=True, exist_ok=True)
            dest.write_text(data, encoding="utf-8")
        self.source = self.tmp / "desired.yaml"
        self.source.write_text("apps: []\n", encoding="utf-8")

    def fake_docker(self, *args, **kwargs):
        self.calls.append(args)
        if args[:2] == ("image", "save"):
            Path(args[3]).write_bytes(b"images")
        elif args[:2] == ("volume", "inspect"):
            return json.dumps([{"Labels": self.labels, "Driver": "local"}])
        elif args[:2] == ("volume", "create"):
            self.labels["pagehub.restore"] = args[-2].split("=")[1]
        elif args[:2] == ("ps", "-aq") and args[-1].startswith("volume="):
            return "demo-container"
        elif args[0] == "inspect":
            return json.dumps([{"Config": {"Labels": self.labels}, "State": {"Status": "running"}}])
        elif args[0] == "run" and "-cpf" in args:
            with tarfile.open(fileobj=kwargs["stdout"], mode="w") as archive:
                item = tarfile.TarInfo("db.txt")
                item.size = 3
                archive.addfile(item, io.BytesIO(b"123"))
        elif args[0] == "run" and "-xpf" in args:
            with tarfile.open(fileobj=kwargs["stdin"]) as archive:
                self.assertEqual(archive.extractfile("db.txt").read(), b"123")
        return ""

    @staticmethod
    def social_backup(args, **kwargs):
        db = sqlite3.connect(args[-1])
        db.executescript("CREATE TABLE settings(id, enabled); INSERT INTO settings VALUES(1,1);"
                         "CREATE TABLE messages(id,content,created_at,sender_hash,visible);")
        db.close()

    def pack(self):
        (self.root / "current").symlink_to(self.release, target_is_directory=True)
        origin = self.origin
        as_posix = Path.as_posix
        root = self.root
        # 仅把测试主机临时路径映射成发行登记使用的 Linux 绝对路径。
        with patch.object(Path, "as_posix", lambda p: origin if p == root else as_posix(p)), \
             patch.object(transfer, "docker", self.fake_docker), patch.object(transfer, "lock"), \
             patch.object(transfer.subprocess, "run", self.social_backup), \
             patch.object(transfer, "ADMIN", self.source), patch.dict(os.environ, {"PAGEHUB_CONFIG_FILE": str(self.source)}):
            transfer.export(self.root, self.archive)

    def test_refuse_renewal_in_progress(self):
        (self.root / "state/https/caddy/locks/issue_cert_hub.example.org.lock").touch()
        with self.assertRaisesRegex(ValueError, "签发或续期"):
            self.pack()
        self.assertFalse(self.archive.exists())
        self.assertFalse(self.calls)

    def test_invalid_database_before_stop(self):
        with patch.object(transfer, "database_check", side_effect=ValueError("弹幕快照损坏")), \
             self.assertRaisesRegex(ValueError, "弹幕快照损坏"):
            self.pack()
        self.assertFalse(self.calls)
        self.assertFalse(self.archive.exists())

    def test_check_volume_after_restart(self):
        checked = []

        def check(file):
            self.assertIn(("start", "demo-container"), self.calls)
            checked.append(file.name)
            raise ValueError("数据卷归档损坏")

        with patch.object(transfer, "check_volume", check), self.assertRaisesRegex(ValueError, "数据卷归档损坏"):
            self.pack()
        self.assertEqual(checked, ["pagehub-demo_db.tar"])
        self.assertFalse(self.archive.exists())

    def test_check_volume_end(self):
        with tarfile.open(self.archive, "w") as archive:
            archive.addfile(tarfile.TarInfo("empty"))
        valid = self.archive.read_bytes()
        transfer.check_volume(self.archive)
        for invalid in (valid[:512], valid[:1024], valid + b"unexpected"):
            self.archive.write_bytes(invalid)
            with self.assertRaisesRegex(ValueError, "数据卷归档"):
                transfer.check_volume(self.archive)

    def test_refuse_changed_key(self):
        snapshot = transfer.certificate_snapshot
        key = self.root / "state/https/caddy/certificates/test/site.key"

        def rotate(root):
            files = snapshot(root)
            key.write_text("another-mock-key")
            return files

        with patch.object(transfer, "certificate_snapshot", rotate), self.assertRaisesRegex(ValueError, "证书发生变化"):
            self.pack()
        self.assertFalse(self.archive.exists())

    def test_round_trip(self):
        self.pack()
        result = transfer.unpack(self.archive, transfer.digest(self.archive), self.stage)
        self.assertEqual(result, self.origin)
        self.assertEqual((self.stage / "desired.yaml").read_bytes(), self.source.read_bytes())
        self.assertFalse((self.stage / "secrets/admin.token").exists())
        self.assertEqual((self.stage / "secrets/admin-password.json").read_text(), "fake")
        self.assertTrue((self.stage / "secrets/natfrp.env").is_file())
        self.assertEqual((self.stage / "state/https/caddy/acme/test/users/key").read_text(), "mock-account")
        self.assertEqual((self.stage / "state/https/caddy/certificates/test/site.key").read_text(), "mock-private")
        self.assertFalse((self.stage / "state/https/caddy/locks").exists())
        self.assertFalse((self.stage / "state/https/pagehub.sock").exists())
        self.assertEqual(transfer.read_json(self.stage / "state/portal/ui-settings.json")["revision"], 7)
        self.assertFalse((self.stage / "state/manager").exists())
        self.assertFalse((self.stage / "backups").exists())
        self.assertIn(("start", "demo-container"), self.calls)
        with patch.object(transfer, "docker", self.fake_docker):
            transfer.load_images_and_volumes(self.stage)
        self.assertTrue(any("-xpf" in call for call in self.calls))

    def test_reject_corrupt_and_wrong_architecture(self):
        self.pack()
        with self.assertRaisesRegex(ValueError, "摘要"):
            transfer.unpack(self.archive, "0" * 64, self.stage)
        self.assertFalse(list(self.stage.iterdir()))
        with patch.object(transfer.platform, "machine", return_value="different"), self.assertRaisesRegex(ValueError, "架构"):
            transfer.unpack(self.archive, transfer.digest(self.archive), self.stage)

    def test_refuse_links_escape_and_occupied_volume(self):
        with self.assertRaises(ValueError):
            transfer.check_member(tarfile.TarInfo("../outside"))
        link = tarfile.TarInfo("private")
        link.type = tarfile.SYMTYPE
        with self.assertRaises(ValueError):
            transfer.check_member(link)
        info = dict(projects=[], volumes={"occupied": []})
        with patch.object(transfer, "query", side_effect=lambda *a: "occupied" if a == ("volume", "ls", "-q") else ""):
            with self.assertRaisesRegex(ValueError, "同名卷"):
                transfer.check_target(info)

    def test_reject_mismatched_directory_before_docker(self):
        self.record["directory"] = "/srv/other/" + self.folder.as_posix()
        self.registry.write_text(json.dumps({"schema_version": 1, "apps": [self.record]}), encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "登记目录与原安装路径不一致"):
            self.pack()
        self.assertFalse(self.calls)
        self.assertFalse(self.archive.exists())

    def test_reject_missing_portal_image_before_docker(self):
        settings = self.root / "state/portal/ui-settings.json"
        missing = "/_pagehub/api/portal/images/background-" + "b" * 64 + ".png"
        settings.write_text(json.dumps({"schemaVersion": 1, "profile": {"backgroundPaths": [missing]}}))
        with self.assertRaisesRegex(ValueError, "展示图片"):
            self.pack()
        self.assertFalse(self.calls)
        self.assertFalse(self.archive.exists())

    def test_reject_invalid_portal_config_during_unpack(self):
        self.pack()
        with tarfile.open(self.archive) as archive:
            offset = archive.getmember("state/portal/ui-settings.json").offset_data
        with self.archive.open("r+b") as stream:
            stream.seek(offset)
            stream.write(b'{"schemaVersion":2')
        with self.assertRaisesRegex(ValueError, "展示配置"):
            transfer.unpack(self.archive, transfer.digest(self.archive), self.stage)

    def test_resume_on_failed_snapshot(self):
        with patch.object(transfer, "volume_tar", side_effect=ValueError("模拟磁盘已满")), \
             self.assertRaisesRegex(ValueError, "模拟磁盘已满"):
            self.pack()
        self.assertIn(("stop", "--time", "60", "demo-container"), self.calls)
        self.assertIn(("start", "demo-container"), self.calls)
        self.assertFalse(self.archive.exists())


if __name__ == "__main__":
    unittest.main()
