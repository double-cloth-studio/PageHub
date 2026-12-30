export type Cell = { x: number; y: number };
export type Direction = "up" | "down" | "left" | "right";
export type GameMode = "auto" | "manual" | "paused" | "dead" | "won";
const vectors: Record<Direction, Cell> = {
  up: { x: 0, y: -1 },
  down: { x: 0, y: 1 },
  left: { x: -1, y: 0 },
  right: { x: 1, y: 0 },
};
const directions = Object.values(vectors);
export const automaticSpeed = 8;
export const same = (a: Cell, b: Cell) => a.x === b.x && a.y === b.y;

// 偶数列棋盘的闭合回路，预留最上行作为返回通道。
export function hamiltonian(columns: number, rows: number): Cell[] {
  const route: Cell[] = [{ x: 0, y: 0 }];
  for (let x = 0; x < columns; x++) {
    for (let y = 1; y < rows; y++) route.push({ x, y: x % 2 ? rows - y : y });
  }
  for (let x = columns - 1; x > 0; x--) route.push({ x, y: 0 });
  return route;
}

// 每组数字是依次经过的行（纵向移动时为列）。同一图形可以向两侧翻转。
function* pathLevels(span: number, start: number, end: number, width: number, score: number) {
  const middle = Math.round((start + end) / 2);
  // 两次折返最多多走四倍波幅，额外路程不超过直达距离的一半或 16 格。
  const drift = Math.abs(end - start);
  const distance = span + drift;
  const height = Math.min(4, Math.floor(distance / 8));
  const offsets = score % 4 < 2 ? [height, -height] : [-height, height];
  const bends = offsets.map((h) => [start, middle + h, middle - h, end]);
  const waves = offsets.map((h) => [start, start + h, middle, end + h, end]);
  const patterns = score % 2 ? [waves, bends] : [bends, waves];

  const steps = Math.min(5, Math.floor(span / 4), Math.floor(drift / 3));
  if (steps >= 2) {
    const stairs = Array.from({ length: steps + 1 }, (_, i) =>
      start + Math.round(((end - start) * i) / steps),
    );
    if (score % 3 === 2 || drift >= span / 2) patterns.unshift([stairs]);
    else patterns.push([stairs]);
  } else if (score % 3 === 2) {
    const arches = offsets.map((h) => [start, start + h, middle + 2 * h, end + h, end]);
    patterns.unshift(arches);
  }

  // 跨距较短或没有空间容纳完整图形时，尝试简单的单次折返。
  const rise = Math.min(5, Math.floor(distance / 4));
  patterns.push([
    [start, Math.min(start, end) - rise, end],
    [start, Math.max(start, end) + rise, end],
  ]);
  for (const pair of patterns) {
    const valid = pair.filter(
      (levels) =>
        levels.length * 3 <= span &&
        levels.every((value, i) =>
          value >= 0 && value < width && (!i || Math.abs(value - levels[i - 1]!) >= 2),
        ),
    );
    if (!valid.length) continue;
    yield valid;
    // 去掉首段或尾段，可从侧面起步或进食，不必紧贴蛇身打小弯。
    yield valid.map((levels) => levels.slice(1));
    yield valid.map((levels) => levels.slice(0, -1));
  }
}

export class SnakeEngine {
  cells: Cell[] = [];
  food: Cell | null = null;
  mode: GameMode = "auto";
  direction: Direction = "down";
  score = 0;
  speed = 8;
  colorPhase = 0;
  recycling = false;
  private turned = false;
  private steps = 0;
  initialLength = 0;
  route!: Cell[];
  private indices!: Int32Array;
  private distances!: Int32Array;
  private queue!: Int32Array;
  private plan: Cell[] = [];
  private restartTicks = 0;

  constructor(
    public columns: number,
    public rows: number,
    private random = Math.random,
  ) {
    this.columns = Math.max(4, columns - (columns % 2));
    this.rows = Math.max(4, rows);
    this.buildBoard();
    this.reset();
  }

  private key({ x, y }: Cell) {
    return y * this.columns + x;
  }

  private buildBoard() {
    this.route = hamiltonian(this.columns, this.rows);
    this.indices = new Int32Array(this.route.length);
    this.distances = new Int32Array(this.route.length);
    this.queue = new Int32Array(this.route.length);
    this.route.forEach((cell, index) => (this.indices[this.key(cell)] = index));
  }

  get maxGrowthLength() {
    return Math.max(this.initialLength + 1, Math.min(320, Math.floor(this.route.length * 0.35)));
  }
  get isAutomatic() {
    return this.mode === "auto" || this.restartTicks > 0;
  }

  // 在资料两侧或窄屏上下方折出连续的蛇身，四周留一格供接管时转向。
  private openingBody() {
    const narrow = this.columns < 32;
    const run = Math.max(3, Math.floor(this.columns / 12) + 1);
    const rise = Math.max(2, Math.floor(this.rows * (narrow ? 0.14 : 0.24)));
    const body: Cell[] = [];
    let y = 0;
    for (let x = 0; body.length < this.initialLength; x++) {
      body.push({ x, y });
      if ((x + 1) % run) continue;
      const dy = y === 0 ? 1 : -1;
      for (let i = 0; i < rise && body.length < this.initialLength; i++) {
        y += dy;
        body.push({ x, y });
      }
    }
    const width = body.at(-1)!.x + 1;
    if (width > this.columns - 2) return;
    const left =
      1 + Math.floor(this.random() * Math.max(1, this.columns * (narrow ? 0.8 : 0.32) - width));
    const top = Math.max(
      1,
      Math.floor(this.rows * (narrow ? 0.12 + this.random() * 0.06 : 0.16 + this.random() * 0.44)),
    );
    const mirrorX = this.random() < 0.5;
    const mirrorY = this.random() < 0.5;
    return body.reverse().map(({ x, y }) => ({
      x: mirrorX ? this.columns - 1 - left - x : left + x,
      y: mirrorY ? this.rows - 1 - top - y : top + y,
    }));
  }

  reset(mode: GameMode = "auto") {
    const longest = Math.min(36, Math.max(5, Math.floor(this.route.length * 0.025)));
    const shortest = Math.ceil(longest * 0.55);
    this.initialLength = shortest + Math.floor(this.random() * (longest - shortest + 1));
    const body =
      mode === "auto" && this.rows >= 12 && this.columns >= 14 ? this.openingBody() : null;
    if (body) {
      this.cells = body;
      const [head, neck] = body;
      this.setDirection({ x: 2 * head!.x - neck!.x, y: 2 * head!.y - neck!.y });
    } else {
      // 手动重开和小棋盘直接取闭合回路上的随机连续片段，下一格始终可走。
      const head = Math.floor(this.random() * this.route.length);
      this.cells = Array.from({ length: this.initialLength }, (_, i) => ({
        ...this.route[(head - i + this.route.length) % this.route.length]!,
      }));
      this.setDirection(this.route[(head + 1) % this.route.length]!);
    }
    this.mode = mode;
    this.score = 0;
    this.speed = 8;
    this.recycling = false;
    this.turned = false;
    this.plan = [];
    this.steps = 0;
    this.restartTicks = 0;
    this.placeFood(mode === "auto");
  }

  manual(direction?: Direction) {
    this.restartTicks = 0;
    this.mode = "manual";
    this.plan = [];
    this.turned = false;
    if (direction) this.turn(direction);
  }

  automatic() {
    if (this.restartTicks > 0) return;
    this.mode = "auto";
    this.turned = false;
    this.plan = [];
  }

  // 触屏横竖切换时棋盘随之转向，再平移到新边界内，保留整局进度。
  resize(columns: number, rows: number, rotation?: "clockwise" | "counterclockwise") {
    if (rotation) {
      const rotate = (cell: Cell): Cell =>
        rotation === "clockwise"
          ? { x: this.rows - 1 - cell.y, y: cell.x }
          : { x: cell.y, y: this.columns - 1 - cell.x };
      const head = this.cells[0]!;
      const vector = vectors[this.direction];
      const next = rotate({ x: head.x + vector.x, y: head.y + vector.y });
      this.cells = this.cells.map(rotate);
      if (this.food) this.food = rotate(this.food);
      this.setDirection(next);
    }
    const points = this.food ? [...this.cells, this.food] : this.cells;
    const xs = points.map((cell) => cell.x);
    const ys = points.map((cell) => cell.y);
    // 缩窗保留原有的边缘通道，避免把蛇头夹在边界与蛇身之间。
    const fit = (size: number, previous: number, values: number[]) => {
      const min = Math.min(...values);
      const max = Math.max(...values);
      const margin = Number(max < previous - 1);
      size = Math.max(4, size, max - min + 1 + margin + Number(min > 0));
      return { size, shift: Math.min(0, size - 1 - margin - max) };
    };
    const horizontal = fit(columns, rotation ? this.rows : this.columns, xs);
    const vertical = fit(rows, rotation ? this.columns : this.rows, ys);
    columns = horizontal.size;
    columns += columns % 2;
    rows = vertical.size;
    const dx = horizontal.shift;
    const dy = vertical.shift;
    this.columns = columns;
    this.rows = rows;
    this.cells = this.cells.map((cell) => ({ x: cell.x + dx, y: cell.y + dy }));
    if (this.food) this.food = { x: this.food.x + dx, y: this.food.y + dy };
    this.buildBoard();
    if (this.food && !this.inside(this.food)) this.placeFood();
    this.plan = [];
  }

  private isOrdered() {
    let distance = 0;
    for (let i = this.cells.length - 1; i > 0; i--) {
      const tail = this.indices[this.key(this.cells[i]!)]!;
      const head = this.indices[this.key(this.cells[i - 1]!)]!;
      distance += (head - tail + this.route.length) % this.route.length;
    }
    return distance < this.route.length;
  }

  private inside({ x, y }: Cell) {
    return x >= 0 && x < this.columns && y >= 0 && y < this.rows;
  }

  // 0 表示未访问，-1 表示蛇身，下一步会腾出的尾格可通行。
  private search(body: Cell[], start: Cell, target: Cell) {
    const { distances, queue, columns } = this;
    distances.fill(0);
    for (let i = 1; i < body.length - 1; i++) distances[this.key(body[i]!)] = -1;
    const end = this.key(target);
    queue[0] = this.key(start);
    distances[queue[0]] = 1;
    let size = 1;
    for (let cursor = 0; cursor < size && !distances[end]; cursor++) {
      const point = queue[cursor]!;
      const x = point % columns;
      for (const vector of directions) {
        if (x + vector.x < 0 || x + vector.x >= columns) continue;
        const next = point + vector.x + vector.y * columns;
        if (next < 0 || next >= distances.length || distances[next]) continue;
        distances[next] = distances[point]! + 1;
        queue[size++] = next;
      }
    }
    return { reachable: distances[end]! > 0, space: size };
  }

  private escape(body: Cell[]) {
    return this.search(body, body[0]!, body[body.length - 1]!);
  }

  // 模拟吞食后的蛇身，确认还能追到尾巴才采用整条路线。
  private safeMeal(path: Cell[]) {
    const length = this.cells.length + (this.recycling ? 0 : 1);
    const future = [...path].reverse().concat(this.cells).slice(0, length);
    return this.escape(future).reachable;
  }

  // 按首页的窄屏和矮屏布局估算文字范围，不把文字当成碰撞边界。
  private overText({ x, y }: Cell) {
    const narrow = this.columns < 32;
    const compact = this.rows <= 26 && this.columns > this.rows;
    return (
      Math.abs((x + 0.5) / this.columns - 0.5) < (narrow ? 0.38 : 0.18) &&
      Math.abs((y + 0.5) / this.rows - (compact ? 0.33 : 0.48)) < (narrow ? 0.06 : 0.09)
    );
  }

  private patternedPath(target: Cell) {
    const [head, neck, third] = this.cells;
    const horizontal = Math.abs(target.x - head.x) >= Math.abs(target.y - head.y);
    const along = horizontal ? "x" : "y";
    const across = horizontal ? "y" : "x";
    const delta = target[along] - head[along];
    const span = Math.abs(delta);
    if (span < 9) return;

    const width = horizontal ? this.rows : this.columns;
    const patterns = pathLevels(span, head[across], target[across], width, this.score);
    // 进食前每步至少腾出一格，只穿过在上一步就已腾空的旧蛇身。
    const release = new Map(this.cells.map((cell, i) => [this.key(cell), this.cells.length - i]));
    // 主轴只向目标推进，每段至少推进三格，路线不会自交。
    const trace = (lanes: number[]) => {
      const path: Cell[] = [];
      let point = head;
      const line = (axis: "x" | "y", to: number) => {
        const step = Math.sign(to - point[axis]);
        while (point[axis] !== to) {
          point = { ...point, [axis]: point[axis] + step };
          if ((release.get(this.key(point)) ?? 0) > path.length) return false;
          path.push(point);
        }
        return true;
      };
      for (const [i, level] of lanes.entries()) {
        const stop = head[along] + Math.round((delta * (i + 1)) / lanes.length);
        if (!line(across, level) || !line(along, stop)) return;
      }
      if (line(across, target[across])) return path;
    };

    const justTurned = third && head.x !== third.x && head.y !== third.y;
    let fallback: Cell[] | undefined;
    for (const pair of patterns) {
      let best: Cell[] | undefined;
      let bestOverlap = Infinity;
      for (const lanes of pair) {
        const path = trace(lanes);
        if (!path || (best && path.length > best.length)) continue;
        if (justTurned && path[0]!.x !== neck.x && path[0]!.y !== neck.y) {
          if (!fallback && this.safeMeal(path)) fallback = path;
          continue;
        }
        // 偶尔在同一图形的两个朝向间比较文字遮挡，不为避字增加路程或拐角。
        let overlap = 0;
        if (this.score % 3 === 0 && pair.length > 1) {
          for (const cell of path) if (this.overText(cell)) overlap++;
        }
        if (overlap >= bestOverlap || !this.safeMeal(path)) continue;
        if (!overlap) return path;
        best = path;
        bestOverlap = overlap;
      }
      if (best) return best;
    }
    return fallback;
  }

  private foodPath(target: Cell) {
    const pattern = this.patternedPath(target);
    if (pattern) return pattern;
    const path: Cell[] = [];
    let point = this.cells[0]!;
    if (!this.search(this.cells, target, point).reachable) return;
    let steps = this.distances[this.key(point)]! - 1;
    let heading = vectors[this.direction];
    // 近处或空间不足时沿距离递减的方向走，能直行就不额外拐弯。
    while (steps > 0) {
      const choices = directions.filter(({ x, y }) => {
        const next = { x: point.x + x, y: point.y + y };
        return this.inside(next) && this.distances[this.key(next)] === steps;
      });
      if (!choices.includes(heading)) heading = choices[0]!;
      point = { x: point.x + heading.x, y: point.y + heading.y };
      path.push(point);
      steps--;
    }
    if (path.length && this.safeMeal(path)) return path;
  }

  private autoNext(head: Cell): Cell {
    const destination = this.plan.at(-1);
    if (this.food && (!destination || !same(destination, this.food))) {
      const path = this.foodPath(this.food);
      if (path) this.plan = path;
    }
    // 中途投喂的新目标暂时不安全时，沿已验证的路线走一步，再尝试改道。
    if (this.plan.length) return this.plan.shift()!;
    if (this.isOrdered()) {
      const index = this.indices[this.key(head)]!;
      return this.route[(index + 1) % this.route.length]!;
    }
    // 脱离回路后先找仍有退路的邻格，条件相同时延续当前朝向。
    const body = this.cells.slice(0, -1);
    const free = directions
      .map(({ x, y }) => ({ x: head.x + x, y: head.y + y }))
      .filter((point) => this.inside(point) && !body.some((cell) => same(cell, point)));
    if (!free.length) return head;
    const options = free.map((point) => {
      const growing = this.food && same(point, this.food) && !this.recycling;
      const { reachable, space } = this.escape([point, ...(growing ? this.cells : body)]);
      // 缩放或中途改道可能暂时隔开头尾，此时去最大的空区等待尾部腾出通道。
      return { point, room: reachable ? Infinity : space };
    });
    const best = Math.max(...options.map(({ room }) => room));
    const choices = options.filter(({ room }) => room === best);
    const heading = vectors[this.direction];
    const straight = { x: head.x + heading.x, y: head.y + heading.y };
    return (choices.find(({ point }) => same(point, straight)) ?? choices[0]!).point;
  }

  interact(point: Cell) {
    if (!this.inside(point) || !Number.isInteger(point.x) || !Number.isInteger(point.y)) return;
    if (this.mode === "auto") {
      const index = this.cells.findIndex((cell) => same(cell, point));
      if (index >= 0) return { type: "pet", index } as const;
      this.food = { ...point };
      return { type: "feed" } as const;
    }
    if (this.mode !== "manual") return;
    const head = this.cells[0]!;
    const dx = point.x - head.x;
    const dy = point.y - head.y;
    if (Math.abs(dx) > Math.abs(dy)) this.turn(dx > 0 ? "right" : "left");
    else if (dy) this.turn(dy > 0 ? "down" : "up");
  }

  turn(direction: Direction) {
    if (this.turned) return;
    const current = vectors[this.direction];
    const next = vectors[direction];
    if (current.x + next.x === 0 && current.y + next.y === 0) return;
    // 回路恰好在蛇头转弯时，开场方向与颈部方向不在同一轴上。
    const [head, neck] = this.cells;
    if (head!.x + next.x === neck!.x && head!.y + next.y === neck!.y) return;
    this.direction = direction;
    this.turned = true;
  }

  private setDirection(next: Cell) {
    const head = this.cells[0]!;
    this.direction =
      next.x > head.x ? "right" : next.x < head.x ? "left" : next.y > head.y ? "down" : "up";
  }

  private placeFood(opening = false) {
    // 复用寻路缓冲区，按空格序号等概率选取，满盘时也无需反复试投。
    const occupied = this.distances;
    occupied.fill(0);
    for (const cell of this.cells) occupied[this.key(cell)] = 1;
    if (opening) {
      const [top, bottom] = this.columns < 32 ? [0.14, 0.26] : [0.25, 0.72];
      const side = this.route.filter(
        (cell) =>
          cell.x > this.columns * 0.76 &&
          cell.x < this.columns - 1 &&
          cell.y > this.rows * top &&
          cell.y < this.rows * bottom &&
          !occupied[this.key(cell)],
      );
      if (side.length) {
        this.food = { ...side[Math.floor(this.random() * side.length)]! };
        return;
      }
    }
    let skip = Math.floor(this.random() * (this.route.length - this.cells.length));
    const food = this.route.find((cell) => !occupied[this.key(cell)] && skip-- === 0);
    this.food = food ? { ...food } : null;
  }

  tick() {
    if (this.restartTicks > 0) {
      this.restartTicks--;
      if (this.restartTicks === 0) this.reset();
      return;
    }
    if (this.mode !== "auto" && this.mode !== "manual") return;
    const head = this.cells[0]!;
    let next: Cell;
    if (this.mode === "auto") {
      next = this.autoNext(head);
      // 无路可走时寻路返回原地，保留被困前的朝向。
      if (!same(next, head)) this.setDirection(next);
    } else {
      const vector = vectors[this.direction];
      next = { x: head.x + vector.x, y: head.y + vector.y };
    }
    const eating = !!this.food && same(next, this.food);
    const solid = this.cells.length - (eating && !this.recycling ? 0 : 1);
    if (!this.inside(next) || this.cells.some((cell, i) => i < solid && same(cell, next))) {
      if (this.mode === "auto") this.restartTicks = automaticSpeed;
      this.mode = "dead";
      return;
    }
    this.cells.unshift({ ...next });
    if (!eating || this.recycling) this.cells.pop();
    if (eating) {
      this.score++;
      this.plan = [];
      this.placeFood();
    }
    this.steps++;
    if (this.mode === "auto") {
      if (!this.recycling && this.cells.length >= this.maxGrowthLength) {
        this.recycling = true;
        this.colorPhase = 1 - this.colorPhase;
      }
      if (this.recycling && this.steps % 3 === 0 && this.cells.length > this.initialLength) {
        this.cells.pop();
        if (!this.food) this.placeFood();
      }
      if (this.recycling && this.cells.length <= this.initialLength) this.recycling = false;
    } else if (!this.food) this.mode = "won";
    this.turned = false;
  }
}
