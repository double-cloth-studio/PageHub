import test from "node:test";
import assert from "node:assert/strict";
import { loadModule } from "./load-module.mjs";
const { draftKey, mergeOrder, reorder, shiftSelected } = await loadModule("../src/features/admin/project-order.ts");
const rows = [..."abcde"].map((id, displayOrder) => ({ id, appId: id, displayOrder, keywords: [] }));
const ids = new Set(["b", "d"]);
const sequence = (rows) => rows.map((row) => row.id).join("");

test("排序还原和空字段不要求保存，标题、开关、头像和关键词有差异时要求保存", () => {
  const initial = { projects: rows, profile: { name: "测试" } };
  const draft = structuredClone(initial);
  draft.projects = shiftSelected(draft.projects, ids, -1);
  assert.notEqual(draftKey(initial), draftKey(draft));
  draft.projects = shiftSelected(draft.projects, ids, 1);
  Object.assign(draft.projects[0], { displayOrder: 4, descriptionOverride: "", iconPath: "", sourceType: "app" });
  assert.equal(draftKey(initial), draftKey(draft));
  for (const change of [{ titleOverride: "新" }, { displayEnabled: true }, { keywords: ["1"] }]) {
    const edited = structuredClone(initial);
    Object.assign(edited.projects[0], change);
    assert.notEqual(draftKey(initial), draftKey(edited));
  }
  draft.profile.backgroundPaths = ["a", "b"];
  assert.notEqual(draftKey(initial), draftKey(draft));
  const saved = draftKey(draft);
  draft.profile.backgroundPaths.reverse();
  assert.notEqual(saved, draftKey(draft));
  draft.profile.backgroundPaths = [];
  assert.equal(draftKey(initial), draftKey(draft));
  draft.profile.avatarPath = "a";
  assert.notEqual(draftKey(initial), draftKey(draft));
});
test("多选按原次序拖动或逐项移动，筛选隐藏项位置不变", () => {
  assert.equal(sequence(reorder(rows, 1, 4, ids)), "acebd");
  assert.equal(sequence(reorder(rows, 3, 0, ids)), "bdace");
  assert.equal(sequence(shiftSelected(rows, ids, 1)), "acbed");
  assert.equal(sequence(mergeOrder(rows, [rows[3], rows[1]])), "adcbe");
  assert.equal(sequence(rows), "abcde");
});
