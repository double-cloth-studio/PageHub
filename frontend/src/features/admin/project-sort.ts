import { nextTick, onBeforeUnmount, ref, shallowRef } from "vue";
import { reorder } from "./project-order";
import type { DisplayProject } from "../../models/presentation";

// 拖动时只预排列表。松手才写入草稿，取消时恢复原顺序。
export function useProjectSort(commit: (ordered: DisplayProject[]) => void) {
  const dragged = ref("");
  const order = shallowRef<DisplayProject[]>();
  let cancel: (() => void) | undefined;
  onBeforeUnmount(() => cancel?.());

  function start(event: PointerEvent, projects: DisplayProject[], from: number, selection: Set<string>) {
    if (!event.isPrimary || event.button !== 0 || cancel) return;
    event.preventDefault();
    const ids = new Set(selection);
    const row = (event.currentTarget as HTMLElement).closest("li")!;
    const list = row.closest("ol")!;
    const workspace = list.closest<HTMLElement>(".workspace")!;
    const footer = workspace.querySelector<HTMLElement>(".editor-footer")!;
    const pointer = event.pointerId;
    const grab = event.clientY - row.getBoundingClientRect().top;
    const height = row.offsetHeight;
    // 以初始行中点为交换边界，避免手指停在正在移动的行上反复换位。
    const centers = Array.from(list.children, (child) => {
      const item = child as HTMLElement;
      return item.offsetTop + item.offsetHeight / 2;
    });
    let target = from;
    let y = event.clientY;
    let frame = 0;
    dragged.value = projects[from].id;
    list.setPointerCapture(pointer);

    function update() {
      const top = Math.max(
        0,
        Math.min(
          list.clientHeight - height,
          y - list.getBoundingClientRect().top - list.clientTop - grab,
        ),
      );
      let next = from;
      while (next > 0 && top < centers[next - 1]) next--;
      while (next < centers.length - 1 && top + height > centers[next + 1]) next++;
      if (next !== target) {
        target = next;
        order.value = reorder(projects, from, target, ids);
      }
      nextTick(() => {
        if (dragged.value) row.style.translate = "0 " + (top - row.offsetTop) + "px";
      });
    }
    function tick() {
      frame = 0;
      const upper = workspace.getBoundingClientRect().top + 48;
      const lower = (footer.offsetHeight ? footer.getBoundingClientRect().top : workspace.getBoundingClientRect().bottom) - 48;
      const speed = Math.min(0, y - upper) + Math.max(0, y - lower);
      if (speed) {
        const before = workspace.scrollTop;
        workspace.scrollTop += Math.max(-14, Math.min(14, speed / 3));
        if (workspace.scrollTop !== before) frame = requestAnimationFrame(tick);
      }
      update();
    }
    function move(event: PointerEvent) {
      if (event.pointerId !== pointer) return;
      y = event.clientY;
      if (!frame) frame = requestAnimationFrame(tick);
    }
    function drop(event: PointerEvent) {
      if (event.pointerId !== pointer) return;
      y = event.clientY;
      update();
      if (order.value) commit(order.value);
      finish();
    }
    function escape(event: KeyboardEvent) {
      if (event.key === "Escape") finish();
    }
    function finish() {
      cancelAnimationFrame(frame);
      list.removeEventListener("pointermove", move);
      list.removeEventListener("pointerup", drop);
      list.removeEventListener("lostpointercapture", finish);
      window.removeEventListener("keydown", escape);
      window.removeEventListener("blur", finish);
      if (list.hasPointerCapture(pointer)) list.releasePointerCapture(pointer);
      order.value = undefined;
      dragged.value = "";
      nextTick(() => row.style.removeProperty("translate"));
      cancel = undefined;
    }
    cancel = finish;
    list.addEventListener("pointermove", move);
    list.addEventListener("pointerup", drop);
    list.addEventListener("lostpointercapture", finish);
    window.addEventListener("keydown", escape);
    window.addEventListener("blur", finish);
  }
  return { dragged, order, start };
}
