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
const automaticRestartDelay = 12;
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
  route: Cell[];
  indices: Map<string, number>;
  private plan: Cell[] = [];
  private restartTicks = 0;

  constructor(
    public columns: number,
    public rows: number,
    private random = Math.random,
  ) {
    this.columns = Math.max(4, columns - (columns % 2));
    this.rows = Math.max(4, rows);
    this.route = hamiltonian(this.columns, this.rows);
    this.indices = new Map(this.route.map((cell, index) => [`${cell.x},${cell.y}`, index]));
    this.reset();
  }

  get initialLength() {
    return Math.min(36, Math.max(5, Math.floor(this.route.length * 0.025)));
  }
  get maxGrowthLength() {
    return Math.max(this.initialLength, Math.min(320, Math.floor(this.route.length * 0.35)));
  }
  get isAutomatic() {
    return this.mode === "auto" || this.restartTicks > 0;
  }

  reset(mode: GameMode = "auto") {
    const head = Math.floor(this.route.length * 0.38);
    this.cells = Array.from({ length: this.initialLength }, (_, i) => ({
      ...this.route[(head - i + this.route.length) % this.route.length]!,
    }));
    this.mode = mode;
    this.score = 0;
    this.speed = 8;
    this.recycling = false;
    this.turned = false;
    this.plan = [];
    this.steps = 0;
    this.restartTicks = 0;
    this.setDirection(this.route[(head + 1) % this.route.length]!);
    if (mode === "auto" && this.rows >= 12 && this.columns >= 14) {
      // 沿闭合回路的方向折出开场蛇身，避开资料中心。偶数列向下，奇数列向上。
      const span = Math.max(2, Math.floor(this.columns / 24) * 2);
      let y = Math.floor(this.rows * (this.columns < 32 ? 0.14 : 0.32));
      const height = Math.max(2, Math.floor(this.rows * (this.columns < 32 ? 0.18 : 0.24)));
      const body: Cell[] = [];
      for (let x = 0; x < this.columns && body.length < this.initialLength; x++) {
        body.push({ x, y });
        if ((x + 1) % (span + 1)) continue;
        for (let step = 0; step < height; step++) {
          y += x % 2 ? -1 : 1;
          body.push({ x, y });
        }
      }
      if (body.length >= this.initialLength) {
        this.cells = body.slice(0, this.initialLength).reverse();
        const [front, second] = this.cells;
        this.setDirection({ x: 2 * front!.x - second!.x, y: 2 * front!.y - second!.y });
      }
    }
    this.placeFood(mode === "auto");
  }

  manual(direction: Direction) {
    this.restartTicks = 0;
    this.mode = "manual";
    this.plan = [];
    this.turned = false;
    this.turn(direction);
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
    const minX = Math.min(...xs);
    const minY = Math.min(...ys);
    columns = Math.max(4, columns, Math.max(...xs) - minX + 1);
    columns += columns % 2;
    rows = Math.max(4, rows, Math.max(...ys) - minY + 1);
    const dx = Math.min(0, columns - 1 - Math.max(...xs)) - Math.min(0, minX);
    const dy = Math.min(0, rows - 1 - Math.max(...ys)) - Math.min(0, minY);
    this.columns = columns;
    this.rows = rows;
    this.cells = this.cells.map((cell) => ({ x: cell.x + dx, y: cell.y + dy }));
    if (this.food) this.food = { x: this.food.x + dx, y: this.food.y + dy };
    this.route = hamiltonian(columns, rows);
    this.indices = new Map(this.route.map((cell, index) => [`${cell.x},${cell.y}`, index]));
    if (this.food && !this.indices.has(`${this.food.x},${this.food.y}`)) this.placeFood();
    this.plan = [];
  }

  private isOrdered() {
    let distance = 0;
    for (let i = this.cells.length - 1; i > 0; i--) {
      const tail = this.indices.get(`${this.cells[i]!.x},${this.cells[i]!.y}`)!;
      const head = this.indices.get(`${this.cells[i - 1]!.x},${this.cells[i - 1]!.y}`)!;
      distance += (head - tail + this.route.length) % this.route.length;
    }
    return distance < this.route.length;
  }

  private inside({ x, y }: Cell) {
    return x >= 0 && x < this.columns && y >= 0 && y < this.rows;
  }

  // 0 表示未访问，-1 表示蛇身，下一步会腾出的尾格可通行。
  private search(body: Cell[], start: Cell, target: Cell) {
    const key = (cell: Cell) => cell.y * this.columns + cell.x;
    const distance = new Int32Array(this.route.length);
    for (let i = 1; i < body.length - 1; i++) distance[key(body[i]!)] = -1;
    distance[key(start)] = 1;
    const queue = [start];
    for (let cursor = 0; cursor < queue.length && !distance[key(target)]; cursor++) {
      const point = queue[cursor]!;
      for (const vector of directions) {
        const next = { x: point.x + vector.x, y: point.y + vector.y };
        if (!this.inside(next) || distance[key(next)]) continue;
        distance[key(next)] = distance[key(point)] + 1;
        queue.push(next);
      }
    }
    return {
      distance: (point: Cell) => (this.inside(point) ? distance[key(point)] : -1),
      reachable: distance[key(target)] > 0,
      space: queue.length,
    };
  }

  private escape(body: Cell[]) {
    return this.search(body, body[0]!, body[body.length - 1]!);
  }

  private foodPath(target: Cell) {
    const path: Cell[] = [];
    let point = this.cells[0]!;
    const { distance } = this.search(this.cells, target, point);
    let heading = vectors[this.direction];
    // 等长路线间随机选择，偏好直行，避免每格都拐弯。
    while (distance(point) > 1) {
      const choices = directions.filter(
        ({ x, y }) => distance({ x: point.x + x, y: point.y + y }) === distance(point) - 1,
      );
      if (!choices.includes(heading) || (choices.length > 1 && this.random() < 0.4))
        heading = choices[Math.floor(this.random() * choices.length)]!;
      point = { x: point.x + heading.x, y: point.y + heading.y };
      path.push(point);
    }
    return path;
  }

  private autoNext(head: Cell): Cell {
    const destination = this.plan.at(-1);
    if (this.food && (!destination || !same(destination, this.food))) {
      const path = this.foodPath(this.food);
      if (path.length) {
        // 模拟吞食后的蛇身，确认还能追到尾巴才采用整条路线。
        const length = this.cells.length + (this.recycling ? 0 : 1);
        const future = [...path].reverse().concat(this.cells).slice(0, length);
        if (this.escape(future).reachable) this.plan = path;
      }
    }
    // 中途投喂的新目标暂时不安全时，沿已验证的路线走一步，再尝试改道。
    if (this.plan.length) return this.plan.shift()!;
    if (this.isOrdered()) {
      const index = this.indices.get(`${head.x},${head.y}`)!;
      return this.route[(index + 1) % this.route.length]!;
    }
    // 脱离回路后，随机挑选仍有退路的邻格，避免紧贴尾巴原地绕圈。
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
    return choices[Math.floor(this.random() * choices.length)]!.point;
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
    this.direction = direction;
    this.turned = true;
  }

  private setDirection(next: Cell) {
    const head = this.cells[0]!;
    this.direction =
      next.x > head.x ? "right" : next.x < head.x ? "left" : next.y > head.y ? "down" : "up";
  }

  private placeFood(opening = false) {
    const occupied = new Set(this.cells.map((cell) => `${cell.x},${cell.y}`));
    const free = this.route.filter((cell) => !occupied.has(`${cell.x},${cell.y}`));
    // 窄屏把首颗食物放到右上角，给姓名和主按钮留出空间。
    const [top, bottom] = this.columns < 32 ? [0.14, 0.26] : [0.25, 0.72];
    const side = opening
      ? free.filter(
          ({ x, y }) =>
            x > this.columns * 0.76 &&
            x < this.columns - 1 &&
            y > this.rows * top &&
            y < this.rows * bottom,
        )
      : [];
    const options = side.length ? side : free;
    this.food = options.length ? { ...options[Math.floor(this.random() * options.length)]! } : null;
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
      this.setDirection(next);
    } else {
      const vector = vectors[this.direction];
      next = { x: head.x + vector.x, y: head.y + vector.y };
    }
    const eating = !!this.food && same(next, this.food);
    const body = eating ? this.cells : this.cells.slice(0, -1);
    if (!this.inside(next) || body.some((cell) => same(cell, next))) {
      if (this.mode === "auto") this.restartTicks = automaticRestartDelay;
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
      if (this.recycling && this.steps % 3 === 0 && this.cells.length > this.initialLength)
        this.cells.pop();
      if (this.recycling && this.cells.length <= this.initialLength) this.recycling = false;
    } else if (!this.food) this.mode = "won";
    this.turned = false;
  }
}
