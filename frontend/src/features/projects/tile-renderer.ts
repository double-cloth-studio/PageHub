import { depth, extent, eye, ray, tileGeometry, tileShadow } from "./tile-model";

const vertex = `
  attribute vec3 position, normal;
  varying vec3 point, direction;
  const vec3 camera = vec3(${eye.join(",")});
  void main(){
    direction = normal;
    point = position;
    float w = 1. - point.z / camera.z;
    vec2 screen = point.xy - camera.xy * point.z;
    gl_Position = vec4(screen * vec2(1.,-1.) * (2. / ${extent}), -point.z * 3., w);
  }
`;

const fragment = `
  precision highp float;
  varying vec3 point, direction;
  const vec3 camera = vec3(${eye.join(",")});
  const float depth = ${depth};
  void main(){
    vec3 n = normalize(direction);
    vec3 v = normalize(vec3(camera.xy*camera.z,camera.z) - point);
    vec3 key = normalize(vec3(-${ray[0]}, -${ray[1]}, 1.));
    vec3 sky = normalize(vec3(.9,-.35,.25));
    vec3 halfVector = normalize(v + key);
    float edge = 1.-clamp(n.z,0.,1.);
    float ao = mix(.55,1.,smoothstep(-depth,0.,point.z));
    float kd = max(dot(n,key),0.);
    float fill = max(dot(n,sky),0.);
    vec3 albedo = vec3(.017,.027,.036);
    vec3 light = albedo * (.32 + .65*kd + .2*fill + .12*max(n.y,0.));
    // 侧面接受地面反光，倒角对长条柔光源产生连续的掠射高光。
    vec3 reflected = reflect(-v,n);
    float strip = pow(max(dot(reflected,normalize(vec3(-.48,-1.,.15))),0.),12.);
    float rim = pow(max(dot(reflected,normalize(vec3(1.,-.52,.4))),0.),16.);
    float spec = pow(max(dot(n,halfVector),0.),28.);
    float fresnel = pow(1.-clamp(dot(n,v),0.,1.),3.);
    light += vec3(.82,.92,1.) * (.0025*spec + .074*strip + .09*rim + .022*fresnel);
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
  if (!program) {
    gl.getExtension("WEBGL_lose_context")?.loseContext();
    return;
  }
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
    gl.getExtension("WEBGL_lose_context")?.loseContext();
    return;
  }
  gl.useProgram(program);
  const mesh = tileGeometry();
  const positions = gl.createBuffer(), faces = gl.createBuffer();
  gl.bindBuffer(gl.ARRAY_BUFFER, positions);
  gl.bufferData(gl.ARRAY_BUFFER, mesh.vertices, gl.STATIC_DRAW);
  gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, faces);
  gl.bufferData(gl.ELEMENT_ARRAY_BUFFER, mesh.indices, gl.STATIC_DRAW);
  for (const [name, offset] of [["position", 0], ["normal", 12]] as const) {
    const index = gl.getAttribLocation(program, name);
    gl.enableVertexAttribArray(index);
    gl.vertexAttribPointer(index, 3, gl.FLOAT, false, 24, offset);
  }
  gl.enable(gl.DEPTH_TEST);
  gl.viewport(0, 0, canvas.width, canvas.height);
  gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT);
  gl.drawElements(gl.TRIANGLES, mesh.indices.length, gl.UNSIGNED_SHORT, 0);
  return {
    capture: () => readPoster(canvas, gl),
    dispose() {
      gl.deleteBuffer(positions);
      gl.deleteBuffer(faces);
      gl.deleteProgram(program);
      gl.getExtension("WEBGL_lose_context")?.loseContext();
    },
  };
}

let poster: Promise<string> | undefined;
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
    const deadline = performance.now() + 5000;
    while (!gl.isContextLost() && performance.now() < deadline) {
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

async function capturePoster() {
  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = 768;
  const renderer = createRenderer(canvas);
  if (!renderer) return "";
  try {
    return await renderer.capture();
  } finally {
    renderer.dispose();
  }
}

// 快速进出项目空间时复用正在生成的底图，失败后允许下一次进入重试。
export async function mountTileModel(surface: HTMLElement) {
  const pending = poster ??= capturePoster();
  let image = "";
  try {
    image = await pending;
  } finally {
    if (!image && pending === poster) poster = undefined;
  }
  if (!image || !surface.isConnected) return;
  surface.style.setProperty("--tile-model", `url("${image}")`);
  surface.style.setProperty("--model-size", extent * 100 + "%");
  surface.style.setProperty("--cast", tileShadow(0));
  surface.style.setProperty("--contact", tileShadow(-depth));
  surface.dataset.modeled = "";
}
