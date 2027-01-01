// 按格子的截止时间步进，帧率变化不会改变速度，暂停和调速保留本步的剩余比例。
export function createStepClock() {
  let interval = 0;
  let due = 0;
  let remaining = 1;
  return {
    get running() {
      return interval > 0;
    },
    reset() {
      interval = 0;
      remaining = 1;
    },
    setSpeed(speed: number, now: number) {
      const next = speed ? 1000 / speed : 0;
      if (interval === next) return false;
      if (interval) remaining = Math.min(1, Math.max(0, (due - now) / interval));
      interval = next;
      due = now + remaining * interval;
      return true;
    },
    tick(now: number, readyAt = 0) {
      if (!interval) return false;
      // 新局展开完成后才走第一步。
      due = Math.max(due, readyAt);
      if (now < due) return false;
      // 短暂掉帧时保留步频，给下一格至少留半步。整步错过时丢弃积压。
      due += interval;
      if (due <= now) due = now + interval;
      else due = Math.max(due, now + interval / 2);
      return true;
    },
  };
}
