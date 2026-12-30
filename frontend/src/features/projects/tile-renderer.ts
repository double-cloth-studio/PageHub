import { depth, extent, eye, radius, tileGeometry, tilePose } from "./tile-model";

const vertex = `
  attribute vec3 position, normal;
  uniform mat3 turn;
  uniform float lift;
  uniform bool ground;
  varying vec3 point, direction;
  varying float localZ;
  const vec3 camera = vec3(${eye.join(",")});
  void main(){
    localZ = position.z;
    direction = turn * normal;
    if (ground) {
      point = vec3(position.xy, 0.);
      gl_Position = vec4(position.x, -position.y, .98, 1.);
    } else {
      point = turn * position + vec3(0.,0.,lift);
      float w = 1. - point.z / camera.z;
      vec2 screen = point.xy - camera.xy * point.z;
      gl_Position = vec4(screen * vec2(1.,-1.) * (2. / ${extent}), -point.z * 3., w);
    }
  }
`;

const fragment = `
  precision highp float;
  uniform bool ground;
  uniform float lift;
  uniform mat3 turn;
  varying vec3 point, direction;
  varying float localZ;
  const vec3 camera = vec3(${eye.join(",")});
  const float depth = ${depth};
  const float corner = ${radius};
  float distanceToFootprint(vec2 p){
    vec2 q = abs(p) - vec2(.5 - corner);
    return length(max(q,0.)) + min(max(q.x,q.y),0.) - corner;
  }
  void main(){
    if (ground) {
      // 沿视线还原承影平面，按底面离地高度计算接触阴影和主光半影。
      vec2 hit = point.xy * ${extent / 2} * (1.+depth/camera.z) - camera.xy * depth;
      vec2 base = hit + turn[2].xy * depth;
      float gap = max(0.,lift + dot(base, vec2(turn[0].z,turn[1].z)));
      float d = distanceToFootprint(base);
      float contact = 1.-smoothstep(-.012,.038+gap*.75,d);
      float penumbra = distanceToFootprint(base - vec2(.025,.035));
      float shadow = 1.-smoothstep(-.038,.06+gap*.4,penumbra);
      gl_FragColor = vec4(0.,0.,0.,.30*shadow + .42*contact/(1.+12.*gap));
      return;
    }
    vec3 n = normalize(direction);
    vec3 v = normalize(vec3(camera.xy*camera.z,camera.z) - point);
    vec3 key = normalize(vec3(-1.45,-1.85,1.7) - point);
    vec3 sky = normalize(vec3(.9,-.35,.25));
    vec3 halfVector = normalize(v + key);
    float edge = 1.-clamp(n.z,0.,1.);
    float ao = mix(.55,1.,smoothstep(-depth,0.,localZ));
    float kd = max(dot(n,key),0.);
    float fill = max(dot(n,sky),0.);
    vec3 albedo = vec3(.017,.027,.036);
    vec3 light = albedo * (.36 + 1.04*kd + .2*fill + .12*max(n.y,0.));
    // 侧面接受地面反光，倒角对长条柔光源产生连续的掠射高光。
    vec3 reflected = reflect(-v,n);
    float strip = pow(max(dot(reflected,normalize(vec3(-.48,-1.,.15))),0.),12.);
    float rim = pow(max(dot(reflected,normalize(vec3(1.,-.52,.4))),0.),16.);
    float spec = pow(max(dot(n,halfVector),0.),28.);
    float fresnel = pow(1.-clamp(dot(n,v),0.,1.),3.);
    light += vec3(.82,.92,1.) * (.004*spec + .074*strip + .09*rim + .022*fresnel);
    light += vec3(.014,.022,.026)*lift*13.;
    light += vec3(.105,.137,.169)*edge*(1.-edge);
    light += vec3(.008,.015,.022)*max(n.x,0.) + vec3(.003,.006,.008)*max(n.y,0.);
    gl_FragColor = vec4(sqrt(max(light * ao,vec3(0.))),1.);
  }
`;

function createRenderer(canvas: HTMLCanvasElement) {
  const options: WebGLContextAttributes = {
    alpha: true, antialias: true, depth: true, powerPreference: "low-power",
  };
  const gl = canvas.getContext("webgl2", options) ?? canvas.getContext("webgl", options);
  if (!gl) return;
  const program = gl.createProgram();
  if (!program) return;
  function attach(type: number, source: string) {
    const shader = gl!.createShader(type);
    if (!shader) return;
    gl!.shaderSource(shader, source);
    gl!.compileShader(shader);
    gl!.attachShader(program!, shader);
    gl!.deleteShader(shader);
  }
  attach(gl.VERTEX_SHADER, vertex);
  attach(gl.FRAGMENT_SHADER, fragment);
  gl.linkProgram(program);
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
    gl.deleteProgram(program);
    return;
  }
  gl.useProgram(program);
  const mesh = tileGeometry();
  const positions = gl.createBuffer(), faces = gl.createBuffer();
  const vertices = new Float32Array(mesh.vertices.length + 24);
  vertices.set(mesh.vertices);
  // 额外四点构成承影面，与模型共用一个顶点缓冲区。
  vertices.set([-1,-1,0,0,0,1, 1,-1,0,0,0,1, -1,1,0,0,0,1, 1,1,0,0,0,1], mesh.vertices.length);
  gl.bindBuffer(gl.ARRAY_BUFFER, positions);
  gl.bufferData(gl.ARRAY_BUFFER, vertices, gl.STATIC_DRAW);
  gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, faces);
  gl.bufferData(gl.ELEMENT_ARRAY_BUFFER, mesh.indices, gl.STATIC_DRAW);
  for (const [name, offset] of [["position", 0], ["normal", 12]] as const) {
    const index = gl.getAttribLocation(program, name);
    gl.enableVertexAttribArray(index);
    gl.vertexAttribPointer(index, 3, gl.FLOAT, false, 24, offset);
  }
  const turn = gl.getUniformLocation(program, "turn");
  const height = gl.getUniformLocation(program, "lift");
  const ground = gl.getUniformLocation(program, "ground");
  gl.enable(gl.DEPTH_TEST);
  return {
    capture: () => readPoster(canvas, gl),
    draw(x: number, y: number, lift: number, size: number) {
      const { rotation, matrix } = tilePose(x, y, lift, size);
      gl.viewport(0, 0, canvas.width, canvas.height);
      gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT);
      gl.uniformMatrix3fv(turn, false, rotation);
      gl.uniform1f(height, lift);
      gl.uniform1i(ground, 1);
      gl.drawArrays(gl.TRIANGLE_STRIP, mesh.vertices.length / 6, 4);
      gl.uniform1i(ground, 0);
      gl.drawElements(gl.TRIANGLES, mesh.indices.length, gl.UNSIGNED_SHORT, 0);
      return matrix;
    },
    dispose() {
      gl.deleteBuffer(positions);
      gl.deleteBuffer(faces);
      gl.deleteProgram(program);
      gl.getExtension("WEBGL_lose_context")?.loseContext();
    },
  };
}

let poster = "";
function savePoster(canvas: HTMLCanvasElement) {
  return new Promise<string>((resolve) => {
    canvas.toBlob((blob) => {
      if (!blob) return resolve("");
      const reader = new FileReader();
      reader.onloadend = () => resolve(typeof reader.result === "string" ? reader.result : "");
      reader.readAsDataURL(blob);
    });
  });
}

// 在支持 WebGL 2 的浏览器中异步取回静态帧，避免导出图片时同步等待 GPU。
async function readPoster(canvas: HTMLCanvasElement, gl: WebGLRenderingContext) {
  if (typeof WebGL2RenderingContext === "undefined" || !(gl instanceof WebGL2RenderingContext))
    return savePoster(canvas);
  const buffer = gl.createBuffer();
  if (!buffer) return "";
  const size = canvas.width;
  gl.bindBuffer(gl.PIXEL_PACK_BUFFER, buffer);
  gl.bufferData(gl.PIXEL_PACK_BUFFER, size * size * 4, gl.STREAM_READ);
  gl.readPixels(0, 0, size, size, gl.RGBA, gl.UNSIGNED_BYTE, 0);
  gl.bindBuffer(gl.PIXEL_PACK_BUFFER, null);
  const fence = gl.fenceSync(gl.SYNC_GPU_COMMANDS_COMPLETE, 0);
  gl.flush();
  try {
    if (!fence) return "";
    while (!gl.isContextLost()) {
      await new Promise(requestAnimationFrame);
      const state = gl.clientWaitSync(fence, 0, 0);
      if (state === gl.WAIT_FAILED) return "";
      if (state === gl.TIMEOUT_EXPIRED) continue;
      const pixels = new Uint8Array(size * size * 4);
      gl.bindBuffer(gl.PIXEL_PACK_BUFFER, buffer);
      gl.getBufferSubData(gl.PIXEL_PACK_BUFFER, 0, pixels);
      gl.bindBuffer(gl.PIXEL_PACK_BUFFER, null);
      const copy = document.createElement("canvas");
      copy.width = copy.height = size;
      const context = copy.getContext("2d", { willReadFrequently: true });
      if (!context) return "";
      const image = context.createImageData(size, size);
      const stride = size * 4;
      for (let y = 0; y < size; y++)
        image.data.set(pixels.subarray(y * stride, (y + 1) * stride), (size - 1 - y) * stride);
      context.putImageData(image, 0, 0);
      return savePoster(copy);
    }
    return "";
  } finally {
    gl.deleteSync(fence);
    gl.deleteBuffer(buffer);
  }
}

// 整个项目空间只使用一个 WebGL 上下文。相同机位下静止的卡片共享一次渲染，
// 拖动由浏览器合成层负责，悬停时只重绘指针下的一个模型。
export function mountTileModel(surface: HTMLElement) {
  const canvas = document.createElement("canvas");
  canvas.className = "tile-lighting";
  canvas.setAttribute("aria-hidden", "true");
  canvas.width = canvas.height = poster ? 256 : 768;
  const renderer = createRenderer(canvas);
  if (!renderer) return;
  let disposed = false;
  function display() {
    if (!poster || disposed) return;
    surface.style.setProperty("--tile-model", `url("${poster}")`);
    surface.style.setProperty("--model-size", extent * 100 + "%");
    surface.dataset.modeled = "";
  }
  if (poster) display();
  else {
    renderer.draw(0, 0, 0, 1);
    void renderer.capture().then((url) => {
      poster = url;
      display();
    });
  }
  let active: HTMLElement | undefined, face: HTMLElement | undefined;
  let frame = 0, last = 0, size = 0;
  let x = 0, y = 0, lift = 0, targetX = 0, targetY = 0, targetLift = 0;
  function reset() {
    if (!active) return;
    cancelAnimationFrame(frame);
    if (face) face.style.transform = "";
    active?.classList.remove("lit");
    canvas.remove();
    active = face = undefined;
    frame = last = x = y = lift = targetX = targetY = targetLift = 0;
  }
  function render(time: number) {
    frame = 0;
    if (!active?.isConnected || !face || !renderer) return reset();
    const factor = 1 - Math.exp(-Math.min(50, last ? time - last : 16) / 55);
    last = time;
    x += (targetX - x) * factor;
    y += (targetY - y) * factor;
    lift += (targetLift - lift) * factor;
    const moving = Math.abs(targetX - x) + Math.abs(targetY - y) + Math.abs(targetLift - lift) * 12 > .005;
    if (!moving && !targetLift) return reset();
    const matrix = renderer.draw(x, y, lift, size);
    active.classList.add("lit");
    face.style.transform = "matrix3d(" + matrix.join(",") + ")";
    if (moving) frame = requestAnimationFrame(render);
    else last = 0;
  }
  function point(event: PointerEvent) {
    if (!surface.hasAttribute("data-modeled") || event.pointerType !== "mouse" || event.buttons) return;
    const tile = event.currentTarget as HTMLElement;
    const rect = tile.getBoundingClientRect();
    if (tile !== active) {
      reset();
      active = tile;
      face = tile.querySelector<HTMLElement>(".tile-face")!;
      size = tile.offsetWidth;
      const resolution = Math.min(640, Math.max(256, Math.ceil(rect.width * extent * devicePixelRatio * 1.15)));
      if (canvas.width !== resolution) canvas.width = canvas.height = resolution;
      tile.prepend(canvas);
    }
    targetX = Math.max(-1, Math.min(1, (event.clientX - rect.left) / rect.width * 2 - 1));
    targetY = Math.max(-1, Math.min(1, (event.clientY - rect.top) / rect.height * 2 - 1));
    targetLift = .025 + .035 * (Math.abs(targetX) + Math.abs(targetY));
    if (!frame) frame = requestAnimationFrame(render);
  }
  function leave() {
    targetLift = targetX = targetY = 0;
    if (active && !frame) frame = requestAnimationFrame(render);
  }
  function lost() {
    disposed = true;
    reset();
    delete surface.dataset.modeled;
    surface.style.removeProperty("--tile-model");
    surface.style.removeProperty("--model-size");
  }
  canvas.addEventListener("webglcontextlost", lost);
  return {
    point, leave, reset,
    dispose() {
      canvas.removeEventListener("webglcontextlost", lost);
      lost();
      renderer.dispose();
    },
  };
}
