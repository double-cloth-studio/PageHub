export interface Message {
  id: string;
  content: string;
  created_at: string;
}

export function isMessage(value: unknown): value is Message {
  const row = value as Partial<Message> | null;
  return typeof row?.id === "string" && row.id.length > 0 &&
    typeof row.content === "string" && typeof row.created_at === "string" && row.created_at.length > 0;
}

interface MessagePage {
  enabled: boolean;
  messages: Message[];
  total?: number;
}

export function isMessagePage(value: unknown, admin = false): value is MessagePage {
  const page = value as Partial<MessagePage> | null;
  if (typeof page?.enabled !== "boolean" || !Array.isArray(page.messages) || !page.messages.every(isMessage))
    return false;
  return page.total === undefined ? !admin : Number.isSafeInteger(page.total) && page.total >= page.messages.length;
}

const historyLimit = 50;
export const flightLimit = 6;

export interface Flight {
  line: HTMLSpanElement;
  motion: Animation;
  top: number;
  bottom: number;
  speed: number;
}

// 飘屏穿透点击，只测量鼠标所在轨道。若弹幕还在右侧，返回抵达指针前的等待毫秒数。
export function syncFlightHover(flights: Iterable<Flight>, pointer?: { x: number; y: number }) {
  let delay: number | undefined;
  for (const { line, motion, top, bottom, speed } of flights) {
    let hovered = false;
    if (pointer && pointer.y >= top && pointer.y < bottom) {
      const { left, right } = line.getBoundingClientRect();
      const gap = left - pointer.x;
      if (gap > 0) delay = Math.max(16, gap * 1000 / speed);
      else hovered = pointer.x < right;
    }
    if (hovered && motion.playState === "running") motion.pause();
    else if (!hovered && motion.playState === "paused") motion.play();
  }
  return delay;
}

// 从屏幕两端交替向中间选轨。矮屏先缩小行距，放不下时也不叠放两行。
export function nextFlightTop(
  height: number, lineHeight: number, headerBottom: number, dockTop: number,
  profile: { top: number; bottom: number }, occupied: number[],
) {
  if (occupied.length >= flightLimit || lineHeight <= 0) return;
  const pitch = Math.max(lineHeight, Math.min(lineHeight + 8, Math.floor(height / flightLimit)));
  const free = (y: number) => occupied.every((top) => Math.abs(top - y) >= pitch);
  const first = Math.ceil(headerBottom);
  const last = Math.floor(dockTop - lineHeight);
  for (let offset = 0; offset <= last - first; offset += pitch) {
    const above = first + offset, below = last - offset;
    if (above + lineHeight <= profile.top && free(above)) return above;
    if (below >= profile.bottom && free(below)) return below;
  }
  // 常用区域已满时再考虑顶栏和 Dock，最后才让弹幕经过资料区。
  const rows = Math.floor(height / pitch);
  const margin = Math.floor((height - rows * pitch + pitch - lineHeight) / 2);
  let through: number | undefined;
  for (let i = 0; i < rows / 2; i++) {
    for (const row of [i, rows - 1 - i]) {
      const y = margin + row * pitch;
      if (!free(y)) continue;
      if (y + lineHeight <= profile.top || y >= profile.bottom) return y;
      through ??= y;
    }
  }
  return through;
}

// Social 统一返回 UTC，去掉 Z 后可直接比较整秒和纳秒时间，保留亚毫秒精度。
function newestFirst(a: Message, b: Message) {
  const left = a.created_at.slice(0, -1);
  const right = b.created_at.slice(0, -1);
  if (left !== right) return left > right ? -1 : 1;
  return a.id === b.id ? 0 : a.id > b.id ? -1 : 1;
}

export function mergeHistory(history: Message[], updates: ReadonlyMap<string, Message | null>) {
  const messages = new Map(history.map((item) => [item.id, item]));
  for (const [id, message] of updates) {
    if (message) messages.set(id, message);
    else messages.delete(id);
  }
  return [...messages.values()].sort(newestFirst).slice(0, historyLimit);
}

export function insertMessage(messages: Message[], message: Message) {
  if (messages.some((item) => item.id === message.id)) return messages;
  // 发送响应与 SSE 可能交错，迟到的消息插在其实际时间位置。
  const index = messages.findIndex((item) => newestFirst(message, item) < 0);
  if (index < 0 && messages.length >= historyLimit) return messages;
  const next = messages.slice();
  next.splice(index < 0 ? next.length : index, 0, message);
  if (next.length > historyLimit) next.pop();
  return next;
}
