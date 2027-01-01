<script setup lang="ts">
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  shallowRef,
  watch,
} from "vue";
import { gsap } from "gsap";
import PortalDock from "./features/app-catalog/PortalDock.vue";
import BiteHearts from "./features/snake/BiteHearts.vue";
import type { HeartProgress } from "./features/snake/effects";
import GameHud from "./features/snake/GameHud.vue";
import SnakeWorld from "./features/snake/SnakeWorld.vue";
import ProjectUniverse from "./features/projects/ProjectUniverse.vue";
import type { ProjectSource } from "./features/projects/project-layout";
import { flightLimit, nextFlightTop, syncFlightHover, type Flight, type Message } from "./features/social/messages";
import Icon from "./ui/Icon.vue";
import { assetUrl, defaultPresentation, portalEntries, type Presentation } from "./models/presentation";
import PasswordField from "./ui/PasswordField.vue";
import Modal from "./ui/Modal.vue";
import Brand from "./ui/Brand.vue";
import "./ui/portal.css";
import type { Direction } from "./features/snake/engine";
import { closeSession, isExample, loadCatalog, refreshStatuses, request, requestPresentation, requestSession, sessionExpired } from "./api/client";
import type { AppEntry } from "./models/app";

type DashboardModule = typeof import("./features/admin/AdminDashboard.vue");
const AdminDashboard = shallowRef<DashboardModule["default"]>();
let dashboardLoad: Promise<DashboardModule | null> | undefined;

// 样式下载失败后，重复导入可能跳过样式检查，需刷新后重试。
function prepareDashboard() {
  dashboardLoad ??= import("./features/admin/AdminDashboard.vue").catch(() => null);
  return dashboardLoad;
}

type Mode =
  | "HOME_AUTO"
  | "TRANSITION_TO_PROJECTS"
  | "PROJECTS_VIEW"
  | "TRANSITION_FROM_PROJECTS"
  | "TRANSITION_TO_HOME"
  | "GAME_RUNNING"
  | "GAME_PAUSED"
  | "GAME_DEAD"
  | "GAME_WON"
  | "ADMIN_AUTH_ENTRY"
  | "ADMIN_PROJECTS";
const mode = ref<Mode>("HOME_AUTO");
const panel = ref<"status" | "social" | "">("");
const settings = ref<Presentation>(structuredClone(defaultPresentation));
const signature = computed(() => {
  const text = settings.value.profile.signature;
  const motto = defaultPresentation.profile.signature;
  // 旧版默认签名缺少末尾句点，仅在首页补齐，不更改保存的资料。
  const prefix = motto.slice(0, -1);
  const dot = text === motto || text === prefix;
  return { text: dot ? prefix : text, dot };
});
const world = ref<InstanceType<typeof SnakeWorld>>();
const universe = ref<InstanceType<typeof ProjectUniverse>>();
const hero = ref<HTMLElement>();
const flights = ref<HTMLElement>();
const managementLink = ref<HTMLAnchorElement>();
const credentialField = ref<InstanceType<typeof PasswordField>>();
const loginBusy = ref(false);
const restoring = ref(false);
const restoreError = ref("");
const recoveryOpen = ref(false);

const score = ref(0);
const heartProgress = shallowRef<HeartProgress>({ bites: 0 });
const autoCrashed = ref(false);
const speed = ref(8);
const desktop = ref(false);
const sources = ref<ProjectSource[]>([]);
const isGame = computed(() => mode.value.startsWith("GAME_"));
const inProjects = computed(
  () =>
    mode.value === "PROJECTS_VIEW" ||
    mode.value === "TRANSITION_TO_PROJECTS" ||
    mode.value === "TRANSITION_FROM_PROJECTS",
);
let transition: gsap.core.Timeline | undefined;
let clicks: number[] = [];
let returning = false;
const homeUrl = import.meta.env.BASE_URL;
const apps = ref<AppEntry[]>([]);
const passwordInput = ref("");
const token = ref("");
const adminMode = computed(() =>
  isExample ? mode.value === "ADMIN_AUTH_ENTRY" || !!token.value : /^\/admin\/?$/.test(location.pathname),
);
const unlocked = ref(false);
const entryTitle = computed(() => unlocked.value ? "项目管理，免密进入" : "项目管理，需要密码");
let lockTimer: ReturnType<typeof setTimeout> | undefined;
let lockRequest: AbortController | undefined;
let sessionChannel: BroadcastChannel | undefined;
const loading = ref(false);
const notice = ref("");
const error = ref("");
const passwordError = ref("");
const catalogError = ref("");
const snapshot = ref(false);
const busy = ref<Record<string, boolean>>({});
const lastUpdated = ref("");
let timer: ReturnType<typeof setInterval> | undefined;
let disposed = false;
const lifetime = new AbortController();
const authOpen = computed(() => mode.value === "ADMIN_AUTH_ENTRY");
watch(
  () => authOpen.value && !restoring.value && !restoreError.value,
  (open) => {
    if (open && adminMode.value) credentialField.value?.focus();
  },
  { flush: "post" },
);
const paused = ref(false);
const flying = ref(true);

let probes: AbortController | undefined;
let profileLoaded = false;
async function refresh(force = false) {
  if (disposed || (adminMode.value && !token.value) || (loading.value && !force)) return;
  probes?.abort();
  probes = new AbortController();
  const { signal } = probes;
  loading.value = true;
  try {
    const [catalog] = await Promise.all([
      loadCatalog(token.value, signal),
      !token.value && !profileLoaded ? loadPresentation(signal) : undefined,
    ]);
    if (signal.aborted) return;
    catalogError.value = "";
    snapshot.value = catalog.snapshot;
    const previous = new Map(apps.value.map((entry) => [entry.id, entry.state]));
    const entries = token.value ? catalog.entries : portalEntries(catalog.entries, settings.value);
    apps.value = entries.map((entry) => ({
      ...entry,
      state: catalog.snapshot ? "unknown" : (previous.get(entry.id) ?? "unknown"),
    }));
    if (!catalog.snapshot) await refreshStatuses(apps.value, token.value, signal);
    if (!signal.aborted)
      lastUpdated.value = new Date().toLocaleTimeString("zh-CN", {
        hour: "2-digit",
        minute: "2-digit",
        second: "2-digit",
      });
  } catch (cause) {
    if (signal.aborted) return;
    if (token.value && sessionExpired(cause)) expireSession();
    else {
      catalogError.value = cause instanceof Error ? cause.message : "应用清单加载失败";
      apps.value.forEach((entry) => (entry.state = "unknown"));
    }
  } finally {
    if (!signal.aborted) loading.value = false;
  }
}

// 首页只查询剩余有效期。工作台核对当前会话，不接管其他标签页的新登录。
async function checkLock() {
  if (disposed || (adminMode.value && !token.value)) return;
  lockRequest?.abort();
  lockRequest = new AbortController();
  const { signal } = lockRequest;
  const current = token.value;
  if (current) {
    try {
      const restored = await requestSession(signal);
      if (!signal.aborted && token.value === current && restored !== current) expireSession();
    } catch (cause) {
      if (!signal.aborted && token.value === current && sessionExpired(cause)) expireSession();
    }
    return;
  }
  let remaining = 0;
  try {
    const state = await request<{ expiresInMs: number }>("/admin/api/session", "", "GET", signal);
    remaining = state.expiresInMs;
  } catch {
    // 管理服务不可用时仍允许访问门户。
  }
  if (signal.aborted) return;
  clearTimeout(lockTimer);
  unlocked.value = remaining > 0;
  if (unlocked.value) lockTimer = setTimeout(() => (unlocked.value = false), remaining);
}

function openExampleAdmin() {
  if (loginBusy.value) return;
  lockRequest?.abort();
  probes?.abort();
  panel.value = "";
  mode.value = "ADMIN_AUTH_ENTRY";
  history.replaceState(null, "", "?manage=1");
  void login(true);
}

function navigateExample(event: MouseEvent) {
  if (!isExample) return;
  event.preventDefault();
  if (adminMode.value) {
    void logout("", true);
    void nextTick(() => managementLink.value?.focus({ preventScroll: true }));
  } else openExampleAdmin();
}

async function login(restore = false) {
  const credential = passwordInput.value.trim();
  if ((!restore && !credential) || loginBusy.value) return;
  error.value = "";
  passwordError.value = "";
  notice.value = "";
  restoreError.value = "";
  restoring.value = restore;
  loginBusy.value = true;
  let auth = "";
  try {
    auth = await requestSession(lifetime.signal, restore ? undefined : credential);
    if (!auth) return;
    passwordInput.value = "";
    void prepareDashboard();
    const profile = await requestPresentation(auth, lifetime.signal);
    const dashboard = await prepareDashboard();
    if (disposed || (isExample && !authOpen.value)) return;
    if (!dashboard) throw new Error("工作台加载失败，请刷新页面后重试");
    AdminDashboard.value = dashboard.default;
    settings.value = profile;
    token.value = auth;
    panel.value = "";
    mode.value = "ADMIN_PROJECTS";
    if (!restore) sessionChannel?.postMessage("changed");
    void refresh(true);
  } catch (cause) {
    if (disposed) return;
    if (restore) {
      restoreError.value = cause instanceof Error ? cause.message : "无法检查登录状态";
      return;
    }
    if (!auth && cause instanceof Error && sessionExpired(cause)) {
      passwordError.value = cause.message;
      return;
    }
    error.value = cause instanceof Error ? cause.message : "连接失败";
    if (auth) {
      try {
        await closeSession(auth, lifetime.signal);
      } catch {
        error.value += "，未能确认服务器会话已注销";
      }
    }
  } finally {
    restoring.value = false;
    loginBusy.value = false;
  }
}

function passwordChanged() {
  sessionChannel?.postMessage("password-changed");
  void logout(isExample ? "演示改密成功，仍可使用任意非空密码登录（0000 除外）。" : "密码已更新，请使用新密码登录。");
}

function expireSession() {
  void logout("管理会话已过期，请重新登录。");
}

async function logout(message = "", keepExampleSession = false) {
  const previous = token.value;
  if (!previous && !isExample) return;
  lockRequest?.abort();
  probes?.abort();
  token.value = "";
  passwordInput.value = "";
  apps.value = [];
  settings.value = structuredClone(defaultPresentation);
  profileLoaded = false;
  lastUpdated.value = "";
  error.value = "";
  passwordError.value = "";
  catalogError.value = "";
  notice.value = message;
  panel.value = "";
  busy.value = {};
  loading.value = false;
  recoveryOpen.value = false;
  mode.value = isExample && !message ? "HOME_AUTO" : "ADMIN_AUTH_ENTRY";
  if (isExample && !message) {
    history.replaceState(null, "", location.pathname);
    void refresh(true);
    if (keepExampleSession || !previous) {
      void checkLock();
      return;
    }
  }
  if (!previous || message) return;
  loginBusy.value = true;
  try {
    await closeSession(previous, lifetime.signal);
  } catch (cause) {
    if (!sessionExpired(cause))
      error.value = "未能确认退出登录。请刷新后重试，或清除此站点的 Cookie。";
  } finally {
    loginBusy.value = false;
    sessionChannel?.postMessage("changed");
    if (isExample) void checkLock();
  }
}

async function loadPresentation(signal: AbortSignal) {
  try {
    const data = await requestPresentation("", signal);
    if (signal.aborted) return;
    settings.value = data;
    profileLoaded = true;
  } catch {
    // 保留内置资料，下次刷新再读取。
  }
}
function fallbackAvatar(event: Event) {
  const image = event.target as HTMLImageElement;
  const fallback = assetUrl(defaultPresentation.profile.avatarPath);
  if (image.getAttribute("src") !== fallback) image.src = fallback;
}

function avatarClick() {
  if (mode.value !== "HOME_AUTO") return;
  const now = Date.now();
  clicks = [...clicks.filter((time) => now - time < 2000), now];
  if (clicks.length >= 5) {
    clicks = [];
    transition?.kill();
    panel.value = "";
    if (isExample) openExampleAdmin();
    else location.assign("/admin/");
  }
}
function prepareProjects(count: number, bounds: DOMRectReadOnly) {
  sources.value = world.value?.sources(count, bounds) ?? [];
}
function openProjects(fromHistory = false) {
  if (mode.value !== "HOME_AUTO" || adminMode.value) return;
  panel.value = "";
  mode.value = "TRANSITION_TO_PROJECTS";
  if (!fromHistory) history.pushState({ pagehub: "projects" }, "", "#projects");
  transition?.kill();
  transition = gsap.timeline();
  transition.to(hero.value!, {
    opacity: 0,
    scale: 0.94,
    duration: 0.22,
    ease: "power2.in",
  });
}
async function home(fromHistory = false) {
  if (mode.value === "TRANSITION_FROM_PROJECTS" || mode.value === "TRANSITION_TO_HOME") return;
  if (isGame.value) {
    mode.value = "HOME_AUTO";
    world.value?.automatic();
    await nextTick();
    hero.value?.querySelector<HTMLElement>(".keyboard-hint")?.focus({ preventScroll: true });
    return;
  }
  if (inProjects.value && !fromHistory && history.state?.pagehub === "projects") {
    if (returning) return;
    returning = true;
    history.back();
    return;
  }
  transition?.kill();
  if (inProjects.value) {
    panel.value = "";
    mode.value = "TRANSITION_FROM_PROJECTS";
    await universe.value?.leave();
    if (disposed) return;
  }
  mode.value = "TRANSITION_TO_HOME";
  await nextTick();
  if (disposed) return;
  world.value?.restoreSources();
  panel.value = "";
  transition = gsap.timeline({
    onComplete: () => {
      mode.value = "HOME_AUTO";
      void nextTick(() => hero.value?.querySelector<HTMLElement>(".launch-button")?.focus());
      if (history.state?.pagehub === "projects") openProjects(true);
    },
  });
  transition.to(
    hero.value!,
    { opacity: 1, scale: 1, duration: 0.4 },
    0,
  );
}
function updateGame(gameMode: string, currentScore: number, currentSpeed: number) {
  score.value = currentScore;
  speed.value = currentSpeed;
  autoCrashed.value = !isGame.value && gameMode === "dead";
  if (!isGame.value) return;
  const modes: Record<string, Mode> = {
    manual: "GAME_RUNNING",
    paused: "GAME_PAUSED",
    dead: "GAME_DEAD",
    won: "GAME_WON",
  };
  if (modes[gameMode]) mode.value = modes[gameMode]!;
}
function checkDesktop() {
  desktop.value = matchMedia("(hover: hover) and (pointer: fine) and (min-width: 768px)").matches;
  if (!desktop.value && mode.value === "GAME_RUNNING") world.value?.pause();
}
function clickBoard(event: MouseEvent) {
  if (
    (mode.value !== "HOME_AUTO" && mode.value !== "GAME_RUNNING") ||
    event.defaultPrevented ||
    event.button !== 0 ||
    event.ctrlKey ||
    event.metaKey ||
    event.altKey ||
    event.shiftKey ||
    !(event.target instanceof Element) ||
    !event.target.closest(".snake-world,.home-stage,.site-header") ||
    event.target.closest("a,button") ||
    window.getSelection()?.isCollapsed === false
  )
    return;
  world.value?.interact(event.clientX, event.clientY);
}
function startGame(direction?: Direction) {
  if (mode.value !== "HOME_AUTO" || panel.value || !world.value) return;
  mode.value = "GAME_RUNNING";
  world.value.start(direction);
}
function keyboard(event: KeyboardEvent) {
  if (adminMode.value || event.defaultPrevented) return;
  if (
    event.isComposing ||
    event.ctrlKey ||
    event.metaKey ||
    event.altKey ||
    event.repeat ||
    panel.value ||
    (event.target instanceof HTMLElement &&
      event.target.closest("input,textarea,select,[contenteditable=true]"))
  )
    return;
  if (isGame.value && event.key === "Escape") {
    void home();
    return;
  }
  if ((!desktop.value && !isGame.value) || (!isGame.value && mode.value !== "HOME_AUTO")) return;
  if (
    isGame.value &&
    (event.key === " " || event.key === "Enter") &&
    event.target instanceof HTMLElement &&
    event.target.closest("button")
  )
    return;
  if (isGame.value && event.key === " ") {
    event.preventDefault();
    world.value?.pause();
    return;
  }
  const directions: Record<string, Direction> = {
    ArrowUp: "up",
    ArrowDown: "down",
    ArrowLeft: "left",
    ArrowRight: "right",
  };
  const direction = directions[event.key];
  if (direction) {
    event.preventDefault();
    if (event.shiftKey) {
      if (isGame.value && (direction === "up" || direction === "down"))
        world.value?.speed(direction === "up" ? 1 : -1);
      return;
    }
    if (mode.value === "HOME_AUTO") startGame(direction);
    else if (mode.value === "GAME_RUNNING") world.value?.turn(direction);
    return;
  }
  if (
    isGame.value &&
    (event.key.length === 1 ||
      event.key === "Escape" ||
      event.key === "Enter" ||
      event.key === "Backspace")
  )
    home();
}
function popstate() {
  returning = false;
  if (history.state?.pagehub === "projects") openProjects(true);
  else if (inProjects.value) void home(true);
}
function visibility() {
  clearFlights();
  if (!document.hidden) void checkLock();
  if (document.hidden && mode.value === "GAME_RUNNING") world.value?.pause();
}
function pageShown(event: PageTransitionEvent) {
  if (event.persisted) void checkLock();
}

const activeFlights = new Set<Flight>();
let flightPointer: { x: number; y: number } | undefined;
let hoverTimer = 0;

function updateFlightHover() {
  clearTimeout(hoverTimer);
  const delay = syncFlightHover(activeFlights, flightPointer);
  if (delay !== undefined) hoverTimer = window.setTimeout(updateFlightHover, delay);
}
function moveFlightPointer(event: PointerEvent) {
  if (event.pointerType !== "mouse" || !flying.value || mode.value !== "HOME_AUTO" || panel.value) return;
  flightPointer = { x: event.clientX, y: event.clientY };
  if (activeFlights.size) updateFlightHover();
}
function leaveFlights() {
  flightPointer = undefined;
  updateFlightHover();
}
function clearFlights() {
  clearTimeout(hoverTimer);
  flightPointer = undefined;
  for (const { motion } of activeFlights) motion.cancel();
  activeFlights.clear();
  flights.value?.replaceChildren();
}
watch([mode, panel, flying], clearFlights);

function fly(message: Message) {
  const layer = flights.value;
  if (
    !flying.value ||
    mode.value !== "HOME_AUTO" ||
    panel.value ||
    document.hidden ||
    !layer ||
    activeFlights.size >= flightLimit ||
    !hero.value
  )
    return;
  const line = document.createElement("span");
  line.textContent = message.content;
  const occupied = Array.from(activeFlights, (item) => item.top);
  layer.appendChild(line);
  const height = line.offsetHeight;
  const y = nextFlightTop(
    layer.clientHeight, height,
    document.querySelector(".site-header")!.getBoundingClientRect().bottom,
    document.querySelector(".bottom-dock")!.getBoundingClientRect().top,
    hero.value.getBoundingClientRect(), occupied,
  );
  if (y === undefined) return line.remove();
  line.style.top = `${y}px`;
  const width = line.offsetWidth;
  const speed = desktop.value ? 95 : 68;
  // 匀速平移交给浏览器合成，主线程忙时也无需逐帧改写样式。
  const motion = line.animate(
    [{ transform: `translateX(${innerWidth}px)` }, { transform: `translateX(${-width}px)` }],
    { duration: (innerWidth + width) * 1000 / speed, fill: "both" },
  );
  const flight = { line, motion, top: y, bottom: y + height, speed };
  activeFlights.add(flight);
  motion.onfinish = () => {
    activeFlights.delete(flight);
    line.remove();
  };
  updateFlightHover();
}
function resize() {
  clearFlights();
  checkDesktop();
}
onMounted(() => {
  checkDesktop();
  window.addEventListener("keydown", keyboard);
  window.addEventListener("resize", resize);
  window.addEventListener("blur", leaveFlights);
  window.addEventListener("popstate", popstate);
  document.addEventListener("visibilitychange", visibility);
  if ("BroadcastChannel" in window) {
    sessionChannel = new BroadcastChannel("pagehub-session");
    sessionChannel.onmessage = ({ data }) => {
      if (data === "password-changed" && token.value) expireSession();
      else void checkLock();
    };
  }
  window.addEventListener("pageshow", pageShown);
  if (adminMode.value) {
    mode.value = "ADMIN_AUTH_ENTRY";
    void login(true);
  }
  if (location.hash === "#projects") history.replaceState(null, "", location.pathname);
  if (isExample && new URLSearchParams(location.search).get("manage") === "1") {
    openExampleAdmin();
  } else if (!adminMode.value) {
    void checkLock();
    void refresh();
  }
  timer = setInterval(() => {
    if (!document.hidden && !adminMode.value && unlocked.value) void checkLock();
    if (!document.hidden && !Object.keys(busy.value).length) void refresh();
  }, 30_000);
});
onBeforeUnmount(() => {
  window.removeEventListener("keydown", keyboard);
  window.removeEventListener("resize", resize);
  window.removeEventListener("blur", leaveFlights);
  window.removeEventListener("popstate", popstate);
  document.removeEventListener("visibilitychange", visibility);
  window.removeEventListener("pageshow", pageShown);
  sessionChannel?.close();
  clearTimeout(lockTimer);
  transition?.kill();
  if (hero.value) gsap.killTweensOf(hero.value);
  clearFlights();
  disposed = true;
  lifetime.abort();
  lockRequest?.abort();
  probes?.abort();
  clearInterval(timer);
});
</script>

<template>
  <div
    class="portal-shell"
    :class="{ 'portal-motion': !adminMode, 'game-active': isGame, 'projects-active': inProjects }"
    @click="clickBoard"
    @pointermove.passive="moveFlightPointer"
    @pointerleave="leaveFlights"
    @pointercancel="leaveFlights"
  >
    <!-- 登录时暂停棋盘作为背景。示例进入工作台后保留本局进度。 -->
    <SnakeWorld
      v-if="isExample || !adminMode || authOpen"
      v-show="!token"
      ref="world"
      :backgrounds="adminMode ? undefined : settings.profile.backgroundPaths"
      :active="isGame || (mode === 'HOME_AUTO' && !paused && !panel)"
      @change="updateGame"
      @hearts="heartProgress = $event"
      @layout="universe?.prepare()"
    />
    <template v-if="!adminMode">
      <div ref="flights" class="danmaku-layer" aria-hidden="true"></div>
      <header v-if="!isGame && !inProjects" class="site-header">
        <a :href="homeUrl" aria-label="PageHub 首页" @click.exact.prevent="hero?.scrollIntoView()"><Brand /></a>
        <BiteHearts :progress="heartProgress" :broken="autoCrashed" />
        <div class="portal-controls">
          <span v-if="isExample" class="muted">演示数据 · 刷新还原</span>
          <a
            ref="managementLink"
            class="button"
            :href="isExample ? '?manage=1' : '/admin/'"
            :aria-label="entryTitle"
            :title="entryTitle"
            @click.exact="navigateExample"
          >
            <Icon :name="unlocked ? 'unlock' : 'lock'" :size="18" />项目管理
          </a>
        </div>
        <button
          class="icon-button motion-toggle"
          :aria-label="paused ? '播放棋盘动画' : '暂停棋盘动画'"
          :title="paused ? '播放棋盘动画' : '暂停棋盘动画'"
          @click="paused = !paused"
        >
          <Icon :name="paused ? 'play' : 'pause'" />
        </button>
      </header>
      <div
        v-show="mode !== 'PROJECTS_VIEW' && mode !== 'TRANSITION_FROM_PROJECTS'"
        class="home-stage"
        :inert="mode !== 'HOME_AUTO'"
      >
        <main ref="hero" class="home-hero">
          <div class="hero-group avatar-group">
            <button class="avatar-button" aria-label="个人头像" @click="avatarClick">
              <img
                :src="assetUrl(settings.profile.avatarPath)"
                width="108"
                height="108"
                :alt="`${settings.profile.name} 的头像`"
                @error="fallbackAvatar"
              />
            </button>
          </div>
          <div class="hero-group identity-group">
            <h1 :class="{ 'long-name': settings.profile.name.length > 20 }">
              {{ settings.profile.name
              }}<svg class="name-dot" viewBox="0 0 10 10" aria-hidden="true">
                <path fill="currentColor" d="M0 0h10v10H0z" />
              </svg>
            </h1>
            <p v-if="signature.text">
              {{ signature.text }}<span v-if="signature.dot" class="signature-dot">.</span>
            </p>
          </div>
          <div class="hero-group launch-group">
            <button class="launch-button" @click="openProjects()">
              <span>查看项目<small lang="en">Explore projects</small></span>
              <Icon name="arrow" :size="26" />
            </button>
            <button class="button keyboard-hint" aria-label="接管小蛇" @click="startGame()">
              <template v-if="desktop">
                <kbd v-for="key in ['arrowUp', 'arrowDown', 'back', 'arrow']" :key="key">
                  <Icon :name="key" :size="16" />
                </kbd>
              </template>
              <span>{{ desktop ? "方向键接管小蛇" : "接管小蛇" }}</span>
              <Icon name="play" :size="16" />
            </button>
          </div>
        </main>
      </div>
      <ProjectUniverse
        v-if="inProjects"
        ref="universe"
        :apps="apps"
        :sources="sources"
        :loading="loading"
        :failed="!!catalogError"
        @retry="refresh(true)"
        @prepare="prepareProjects"
        @ready="mode === 'TRANSITION_TO_PROJECTS' && (mode = 'PROJECTS_VIEW')"
        @close="home()"
      />
      <GameHud
        v-if="isGame"
        :mode="mode"
        :score="score"
        :progress="heartProgress"
        :speed="speed"
        :desktop="desktop"
        @pause="world?.pause()"
        @reset="world?.reset(true)"
        @close="home()"
      />
      <PortalDock
        v-model:panel="panel"
        v-model:flying="flying"
        :apps="apps"
        :hidden="isGame"
        :github="settings.profile.githubUrl"
        :last-updated="lastUpdated"
        :loading="loading"
        :snapshot="snapshot"
        :catalog-error="catalogError"
        @refresh="refresh()"
        @message="fly"
      />
    </template>
    <main v-else-if="authOpen" class="login-stage">
      <section class="auth-panel">
        <div class="panel-heading">
          <a :href="homeUrl" aria-label="PageHub 首页" @click.exact="navigateExample"><Brand /></a>
          <a
            class="icon-button"
            :href="homeUrl"
            aria-label="关闭登录，返回首页"
            title="返回首页"
            @click.exact="navigateExample"
          >
            <Icon name="close" />
          </a>
        </div>
        <h1>项目管理</h1>
        <p v-if="restoring" role="status" class="muted">正在检查登录状态…</p>
        <template v-else-if="restoreError">
          <p class="message error" role="alert">{{ restoreError }}</p>
          <button class="button retry" @click="login(true)">重试</button>
        </template>
        <form v-else autocomplete="off" @submit.prevent="login()">
          <p v-if="error" class="message error" role="alert">{{ error }}</p>
          <p v-if="notice" class="message" role="status">{{ notice }}</p>
          <PasswordField
            id="admin-password" ref="credentialField" v-model="passwordInput"
            label="管理员密码" placeholder="请输入管理员密码"
            :busy="loginBusy" :error="passwordError"
            @update:model-value="passwordError = ''; notice = ''"
          >
            <button type="button" class="forgot-link" @click="recoveryOpen = true">忘记密码？</button>
          </PasswordField>
          <button
            class="button primary"
            :aria-busy="loginBusy"
            :disabled="loginBusy || !passwordInput.trim()"
          >
            {{ loginBusy ? "登录中…" : "登录" }}<Icon name="arrow" :size="18" />
          </button>
          <p class="login-duration"><Icon name="clock" :size="15" />此浏览器将保持登录 7 天</p>
          <div v-if="isExample" class="login-demo">
            <Icon name="box" :size="17" />
            <p>输入 <code>0000</code> 可模拟密码错误。<br />其他密码可登录，请勿输入真实密码。</p>
          </div>
        </form>
        <Modal v-if="recoveryOpen" label="忘记密码" dismissible @close="recoveryOpen = false">
          <div class="panel-heading">
            <h2>忘记密码</h2>
            <button type="button" class="icon-button" aria-label="关闭提示" @click="recoveryOpen = false"><Icon name="close" /></button>
          </div>
          <p v-if="isExample" class="message">演示环境无需重设密码，输入 0000 以外的任意非空密码即可登录。</p>
          <p>请在部署 PageHub 的主机上运行以下命令，按提示输入两次新密码。</p>
          <code class="reset-command">sudo pagehub admin set-password</code>
          <p class="muted">重设后，所有设备都需要重新登录。</p>
        </Modal>
      </section>
    </main>
    <AdminDashboard
      v-else-if="token && AdminDashboard"
      v-model:settings="settings"
      v-model:busy="busy"
      :apps="apps"
      :token="token"
      :loading="loading"
      :catalog-error="catalogError"
      :refresh="refresh"
      @logout="logout"
      @password-changed="passwordChanged"
      @home="logout('', true)"
      @expired="expireSession"
    />
  </div>
</template>
