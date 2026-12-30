import type { DisplayProject, Presentation } from "../../models/presentation";

// 位置只由当前数组决定。空的可选字段、恢复默认图标和旧版省略的来源都等价。
export function draftKey({ profile, projects }: Presentation) {
  return JSON.stringify([
    profile.name, profile.signature, profile.avatarPath, profile.backgroundPaths ?? [], profile.githubUrl,
    projects.map((p) => [
      p.id, p.appId, p.sourceType || "app", p.titleOverride || "", p.descriptionOverride || "",
      p.iconPath || "", p.displayEnabled, p.keywords ?? [],
    ]),
  ]);
}

export function reorder(
  rows: DisplayProject[], from: number, to: number, selected: Set<string>,
) {
  if (!rows[from] || !rows[to] || from === to) return rows;
  const ids = selected.has(rows[from].id) ? selected : new Set([rows[from].id]);
  const picked = rows.filter((p) => ids.has(p.id));
  const rest = rows.filter((p) => !ids.has(p.id));
  const before = rows.slice(0, to + Number(to > from)).filter((p) => !ids.has(p.id)).length;
  rest.splice(before, 0, ...picked);
  return rest;
}

// 筛选后排序只替换命中行所在的槽位，未命中的项目保持原位。
export function mergeOrder(all: DisplayProject[], ordered: DisplayProject[]) {
  const ids = new Set(ordered.map((row) => row.id));
  let index = 0;
  return all.map((row) => ids.has(row.id) ? ordered[index++] : row);
}

export function shiftSelected(rows: DisplayProject[], ids: Set<string>, step: -1 | 1) {
  const next = [...rows];
  for (let i = step < 0 ? 1 : next.length - 2; i >= 0 && i < next.length; i -= step) {
    if (ids.has(next[i].id) && !ids.has(next[i + step].id))
      [next[i], next[i + step]] = [next[i + step], next[i]];
  }
  return next;
}
