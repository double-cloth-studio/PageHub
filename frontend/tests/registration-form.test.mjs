import assert from "node:assert/strict";
import test from "node:test";
import { loadModule } from "./load-module.mjs";

const { initialForm, registrationData, uploadKind, validateForm } = await loadModule("../src/features/admin/registration-form.ts");
const file = { token: "temporary-token", sha256: "a".repeat(64), bytes: 260, filename: "demo.zip" };
function form(type) {
  return { ...initialForm(type), id: "my-app", name: "我的应用", path: "", upload: file };
}
test("静态站点和 Compose 工程使用归档令牌，编辑器内容不写入计划", () => {
  for (const type of ["static", "compose"]) {
    const draft = form(type);
    draft.staticDir = "out";
    draft.yaml = "不得回传";
    draft.image = "不得回传";
    assert.equal(validateForm(draft, true, false), undefined);
    assert.equal(uploadKind(draft), type);
    const c = registrationData(draft, "create", false);
    assert.equal(c.files, true);
    assert.equal(c.archive, file.token);
    assert.equal(c.path, "/my-app/");
    assert.equal(JSON.stringify(c).includes("不得回传"), false);
    if (type === "static") assert.equal(c.staticDir, "out");
    else assert.equal(c.composeFile, "compose.yaml");
    draft.upload = undefined;
    assert.equal(validateForm(draft, true, false)[0], "upload");
    if (type === "compose") {
      draft.input = "editor";
      assert.equal(uploadKind(draft), undefined);
      draft.yaml = "";
      assert.equal(validateForm(draft, true, false)[0], "yaml");
    }
  }
});
test("安装包只发固定的目标和暂存令牌，移除不携带提交来源", () => {
  for (const type of ["static","image","compose","external","external-compose"]) {
    const draft = { ...form(type), input: "package", directory: "/srv/private", upstream: "http://test" };
    assert.equal(uploadKind(draft), "package");
    assert.deepEqual(registrationData(draft, "create", false), { id: "my-app", type, mode: "create", archive: file.token });
    assert.deepEqual(registrationData(draft, "remove", false), { id: "my-app", type, mode: "remove" });
  }
});
test("npm 可选任意合法脚本，保留已登记脚本与默认端口", () => {
  const draft = form("node");
  assert.equal(validateForm(draft, true, false)[0], "script");
  draft.script = "dev:lan";
  const change = registrationData(draft, "create", false);
  assert.equal(change.script, "dev:lan");
  assert.equal(change.port, 3000);
  assert.equal(initialForm("node", { id: "my-app", npmScript: "dev:lan" }).script, "dev:lan");
  for (const port of ["", "0", "65536", "3e2"]) {
    draft.port = port;
    assert.equal(validateForm(draft, true, false)[0], "port");
  }
});
test("分类型验证镜像、外部工程和 Git 来源，默认不授予容器操作", () => {
  const image = initialForm("image");
  Object.assign(image, { id: "my-app", name: "镜像", image: "web:latest" });
  assert.equal(validateForm(image, true, false)[0], "image");
  image.image = "web@sha256:" + "a".repeat(64);
  assert.equal(validateForm(image, true, false), undefined);
  const existing = { ...initialForm("external-compose"), id: "my-app", name: "旧站点", upstream: "http://user:pass@web:81" };
  assert.equal(validateForm(existing, true, false)[0], "upstream");
  existing.upstream = "http://web:81";
  existing.directory = "/srv/demo";
  existing.project = "legacy";
  assert.equal(validateForm(existing, true, false), undefined);
  assert.deepEqual(registrationData(existing, "create", false).actions, []);
  assert.equal(registrationData(existing, "replace", false).directory, undefined);
  for (const kind of ["managed-static","managed-compose"]) {
    const draft = initialForm(kind);
    assert.equal(validateForm(draft, true, false), undefined);
    const change = registrationData(draft, "create", false);
    assert.equal(change.type, kind);
    assert.ok(!("diaryPassword" in change));
    draft.path = "/admin/";
    assert.equal(validateForm(draft, true, false)[0], "path");
  }
});
