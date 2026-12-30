export interface Message {
  id: string;
  content: string;
  created_at: string;
}

const historyLimit = 50;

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
