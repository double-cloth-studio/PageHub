// 单位边长为 1，正面在 z = 0，坐标与网页一致，向下为正。
export const depth = 0.125;
export const radius = 0.056;
export const extent = 1.36;
export const eye = [0.39, 0.54, 3.8] as const;

// 圆角截面沿深度依次扫过正面倒角、侧壁和背面倒角，共用相邻三角形的顶点。
export function tileGeometry() {
  const vertices: number[] = [];
  const indices: number[] = [];
  const bevel = 0.018;
  const steps = 8;
  const count = (steps + 1) * 4;
  const top = vertices.length / 6;
  vertices.push(0, 0, 0, 0, 0, 1);
  let previous = 0;
  function ring(angle: number, center: number) {
    const first = vertices.length / 6;
    const radial = Math.cos(angle);
    const nz = Math.sin(angle);
    const z = center + bevel * nz;
    const arc = radius - bevel + bevel * radial;
    for (let corner = 0; corner < 4; corner++) {
      const cx = (corner === 0 || corner === 3 ? 1 : -1) * (0.5 - radius);
      const cy = (corner < 2 ? 1 : -1) * (0.5 - radius);
      for (let step = 0; step <= steps; step++) {
        const t = (corner + step / steps) * Math.PI / 2;
        const x = Math.cos(t), y = Math.sin(t);
        vertices.push(cx + x * arc, cy + y * arc, z, radial * x, radial * y, nz);
      }
    }
    for (let i = 0; i < count; i++) {
      const j = (i + 1) % count;
      if (!previous) indices.push(top, first + i, first + j);
      else indices.push(
        previous + i, first + i, first + j,
        previous + i, first + j, previous + j,
      );
    }
    previous = first;
  }
  for (let i = 5; i >= 0; i--) ring(i * Math.PI / 10, -bevel);
  for (let i = 0; i <= 5; i++) ring(-i * Math.PI / 10, -depth + bevel);
  const bottom = vertices.length / 6;
  vertices.push(0, 0, -depth, 0, 0, -1);
  for (let i = 0; i < count; i++) indices.push(bottom, previous + (i + 1) % count, previous + i);
  return { vertices: new Float32Array(vertices), indices: new Uint16Array(indices) };
}

// 着色器与文字层采用同一个透视投影。CSS 坐标以像素计，需换算平移和齐次分量。
export function tilePose(x: number, y: number, lift: number, size: number) {
  const sx = Math.sin(y * 0.082), cx = Math.cos(y * 0.082);
  const sy = Math.sin(-x * 0.09), cy = Math.cos(-x * 0.09);
  const rotation = new Float32Array([cy, 0, -sy, sy * sx, cx, cy * sx, sy * cx, -sx, cy * cx]);
  const [a, b, f] = eye;
  const matrix = [
    cy + a * sy, b * sy, 0, sy / (size * f),
    (sy - a * cy) * sx, cx - b * cy * sx, 0, -cy * sx / (size * f),
    0, 0, 1, 0,
    -a * lift * size, -b * lift * size, 0, 1 - lift / f,
  ];
  return { rotation, matrix };
}
