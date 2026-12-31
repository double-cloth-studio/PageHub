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
import type { Message } from "./features/social/messages";
import Icon from "./ui/Icon.vue";
import { assetUrl, defaultPresentation, type Presentation } from "./models/presentation";
import Brand from "./ui/Brand.vue";
import "./ui/portal.css";
import type { Direction } from "./features/snake/engine";
import { isExample, loadCatalog, refreshStatuses, request, sessionExpired } from "./api/client";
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
const credentialField = ref<HTMLInputElement>();
const loginBusy = ref(false);
const restoring = ref(false);
const restoreError = ref("");
const allowToken = ref(false);
const loginMethod = ref("password");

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
const visibleApps = computed(() => {
  if (!settings.value.revision)
    return apps.value.filter((app) => app.displayReady ?? app.offlineReady);
  const byId = new Map(apps.value.map((app) => [app.id, app]));
  return [...settings.value.projects]
    .sort((a, b) => a.displayOrder - b.displayOrder)
    .filter((project) => project.displayEnabled)
    .flatMap((project) => {
      const app = byId.get(project.appId);
      return (app?.displayReady ?? app?.offlineReady)
        ? [
            {
              ...app,
              name: project.titleOverride || app.name,
              description: project.descriptionOverride || app.description,
              iconPath: project.iconPath || app.iconPath,
              keywords: project.keywords,
            },
          ]
        : [];
    });
});
let transition: gsap.core.Timeline | undefined;
let clicks: number[] = [];
let returning = false;
const reducedMotion = matchMedia("(prefers-reduced-motion: reduce)");
const homeUrl = import.meta.env.BASE_URL;
const apps = ref<AppEntry[]>([]);
const tokenInput = ref("");
const token = ref("");
const adminMode = computed(() =>
  isExample ? mode.value === "ADMIN_AUTH_ENTRY" || !!token.value : /^\/admin\/?$/.test(location.pathname),
);
const unlocked = ref(false);
const entryTitle = computed(() => unlocked.value ? "项目管理，免密进入" : "项目管理，需要密码");
let lockTimer: ReturnType<typeof setTimeout> | undefined;
let lockCheck = 0;
let sessionChannel: BroadcastChannel | undefined;
const loading = ref(false);
const notice = ref("");
const error = ref("");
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
const paused = ref(reducedMotion.matches);
const flying = ref(!reducedMotion.matches);
function updateMotion() {
  paused.value = reducedMotion.matches;
  flying.value = !paused.value;
  if (paused.value) transition?.progress(1);
}

let probes: AbortController | undefined;
async function refresh(force = false) {
  if (disposed || (adminMode.value && !token.value) || (loading.value && !force)) return;
  probes?.abort();
  probes = new AbortController();
  const { signal } = probes;
  loading.value = true;
  try {
    const catalog = await loadCatalog(token.value, signal);
    if (signal.aborted) return;
    catalogError.value = "";
    snapshot.value = catalog.snapshot;
    const previous = new Map(apps.value.map((entry) => [entry.id, entry.state]));
    apps.value = catalog.entries.map((entry) => ({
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

// 首页只查询剩余有效期。切换标签页时重新核对，过期后立即闭锁。
async function checkLock() {
  if (adminMode.value || disposed) return;
  const check = ++lockCheck;
  let remaining = 0;
  try {
    const state = await request<{ expiresInMs: number }>("/admin/api/session", "", "GET", lifetime.signal);
    remaining = state.expiresInMs;
  } catch {
    // 管理服务不可用时仍允许访问门户。
  }
  if (disposed || check !== lockCheck) return;
  clearTimeout(lockTimer);
  unlocked.value = remaining > 0;
  if (unlocked.value) lockTimer = setTimeout(() => (unlocked.value = false), remaining);
}

function openExampleAdmin() {
  if (loginBusy.value) return;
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
  const credential = tokenInput.value.trim();
  if ((!restore && !credential) || loginBusy.value) return;
  error.value = "";
  notice.value = "";
  restoreError.value = "";
  restoring.value = restore;
  loginBusy.value = true;
  let auth = credential;
  try {
    if (restore || loginMethod.value === "password") {
      const session = await request<{ csrf: string; allowToken?: boolean }>(
        restore ? "/admin/api/session/restore" : "/admin/api/session",
        "",
        "POST",
        lifetime.signal,
        restore ? undefined : { password: credential },
      );
      if (restore) {
        allowToken.value = !!session.allowToken;
        if (!session.csrf) return;
      }
      auth = `session:${session.csrf}`;
      tokenInput.value = "";
      void prepareDashboard();
    }
    // 以管理员资料读取验证两种凭据，避免提前展示控制面或重复拉取清单。
    const profile = await request<Presentation>("/admin/api/portal", auth, "GET", lifetime.signal);
    const dashboard = await prepareDashboard();
    if (disposed || (isExample && !authOpen.value)) return;
    if (!dashboard) throw new Error("工作台加载失败，请刷新页面后重试");
    AdminDashboard.value = dashboard.default;
    settings.value = profile;
    token.value = auth;
    tokenInput.value = "";
    panel.value = "";
    mode.value = "ADMIN_PROJECTS";
    if (!restore && loginMethod.value === "password") sessionChannel?.postMessage("changed");
    void refresh(true);
  } catch (cause) {
    if (disposed) return;
    if (restore) {
      restoreError.value = cause instanceof Error ? cause.message : "无法检查登录状态";
      return;
    }
    error.value = cause instanceof Error ? cause.message : "连接失败";
    if (auth !== credential) {
      try {
        await request("/admin/api/session/logout", auth, "POST", lifetime.signal);
      } catch {
        error.value += "，未能确认服务器会话已注销";
      }
    }
  } finally {
    restoring.value = false;
    loginBusy.value = false;
  }
}

function expireSession() {
  void logout("管理会话已过期，请重新登录。");
}

async function logout(message = "", keepExampleSession = false) {
  const previous = token.value;
  if (!previous && !isExample) return;
  probes?.abort();
  token.value = "";
  tokenInput.value = "";
  apps.value = [];
  settings.value = structuredClone(defaultPresentation);
  lastUpdated.value = "";
  error.value = "";
  catalogError.value = "";
  notice.value = message;
  panel.value = "";
  busy.value = {};
  loading.value = false;
  mode.value = isExample ? "HOME_AUTO" : "ADMIN_AUTH_ENTRY";
  if (isExample) {
    history.replaceState(null, "", location.pathname);
    void loadPresentation();
    void refresh(true);
    if (keepExampleSession || !previous || message) {
      void checkLock();
      return;
    }
  }
  if (!previous.startsWith("session:") || message) return;
  loginBusy.value = true;
  try {
    await request("/admin/api/session/logout", previous, "POST", lifetime.signal);
  } catch (cause) {
    if (!sessionExpired(cause))
      error.value = "未能确认退出登录。请刷新后重试，或清除此站点的 Cookie。";
  } finally {
    loginBusy.value = false;
    sessionChannel?.postMessage("changed");
    if (isExample) void checkLock();
  }
}

async function loadPresentation() {
  try {
    settings.value = await request<Presentation>(
      "/_pagehub/api/portal",
      "",
      "GET",
      lifetime.signal,
    );
  } catch {
    /* 保留编译内资料，目录接口独立可用。 */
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
    duration: reducedMotion.matches ? 0 : 0.22,
    ease: "power2.in",
  });
}
async function home(fromHistory = false) {
  if (mode.value === "TRANSITION_FROM_PROJECTS" || mode.value === "TRANSITION_TO_HOME") return;
  if (isGame.value) {
    mode.value = "HOME_AUTO";
    world.value?.automatic();
    await nextTick();
    hero.value?.querySelector<HTMLElement>(".launch-button")?.focus({ preventScroll: true });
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
    { opacity: 1, scale: 1, duration: reducedMotion.matches ? 0 : 0.4 },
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
function clearFlights() {
  if (!flights.value?.childElementCount) return;
  gsap.killTweensOf(flights.value.children);
  flights.value.replaceChildren();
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
    !hero.value
  )
    return;
  // 每条轨道仅容纳一条消息。按实际资料边缘留出上下空白，不足时仅保留历史。
  const rect = hero.value.getBoundingClientRect();
  const top = document.querySelector(".site-header")!.getBoundingClientRect().bottom;
  const bottom = document.querySelector(".bottom-dock")!.getBoundingClientRect().top;
  const lanes = [top + 8, bottom - 40].filter(
    (y, index) =>
      (index ? y > rect.bottom + 8 : y + 40 < rect.top) &&
      !layer.querySelector(`[data-track="${index}"]`),
  );
  const y = lanes[0];
  if (!y || layer.querySelectorAll("span").length >= 2) return;
  const line = document.createElement("span");
  line.dataset.track = y === top + 8 ? "0" : "1";
  line.textContent = message.content;
  line.style.top = `${y}px`;
  layer.appendChild(line);
  const width = line.offsetWidth;
  gsap.fromTo(
    line,
    { x: innerWidth },
    {
      x: -width,
      duration: (innerWidth + width) / (desktop.value ? 95 : 68),
      ease: "none",
      onComplete: () => line.remove(),
    },
  );
}
function resize() {
  clearFlights();
  checkDesktop();
}
onMounted(() => {
  checkDesktop();
  reducedMotion.addEventListener("change", updateMotion);
  window.addEventListener("keydown", keyboard);
  window.addEventListener("resize", resize);
  window.addEventListener("popstate", popstate);
  document.addEventListener("visibilitychange", visibility);
  if ("BroadcastChannel" in window) {
    sessionChannel = new BroadcastChannel("pagehub-session");
    sessionChannel.onmessage = checkLock;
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
    void loadPresentation();
    void refresh();
  }
  timer = setInterval(() => {
    if (!document.hidden && unlocked.value) void checkLock();
    if (!document.hidden && !Object.keys(busy.value).length) void refresh();
  }, 30_000);
});
onBeforeUnmount(() => {
  reducedMotion.removeEventListener("change", updateMotion);
  window.removeEventListener("keydown", keyboard);
  window.removeEventListener("resize", resize);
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
  probes?.abort();
  clearInterval(timer);
});
</script>

<template>
  <div
    class="portal-shell"
    :class="{ 'game-active': isGame, 'projects-active': inProjects }"
    @click="clickBoard"
  >
    <!-- 管理演示和门户共用同一页，切换时隐藏棋盘并暂停计时，保留本局进度。 -->
    <SnakeWorld
      v-if="isExample || !adminMode"
      v-show="!adminMode"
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
            <button class="avatar-button" aria-label="工作室头像" @click="avatarClick">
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
        :apps="visibleApps"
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
        :apps="visibleApps"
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
        <h1>管理员登录</h1>
        <p v-if="restoring" role="status">正在检查登录状态…</p>
        <template v-else-if="restoreError">
          <p class="message error" role="alert">{{ restoreError }}</p>
          <button class="button" @click="login(true)">重试</button>
        </template>
        <p v-else-if="isExample">输入 0000 可演示密码错误。<br />其他密码可登录，请勿使用真实密码。</p>
        <p v-else-if="loginMethod === 'password'">此浏览器将保持登录 7 天。使用共用设备时，请在离开前退出。</p>
        <p v-else>兼容 Token 仅在当前页面有效。</p>
        <form v-if="!restoring && !restoreError" autocomplete="off" @submit.prevent="login()">
          <div v-if="allowToken" class="segmented" role="group" aria-label="验证方式">
            <button
              v-for="method in ['password', 'token']"
              :key="method"
              type="button"
              class="text-button"
              :aria-pressed="loginMethod === method"
              :disabled="loginBusy"
              @click="
                loginMethod = method;
                tokenInput = '';
                error = '';
                credentialField?.focus();
              "
            >
              <Icon :name="method === 'password' ? 'lock' : 'key'" :size="16" />
              {{ method === "password" ? "密码登录" : "兼容 Token" }}
            </button>
          </div>
          <label for="admin-token">{{
            loginMethod === "password" ? "管理员密码" : "管理 Token"
          }}</label>
          <input
            id="admin-token"
            ref="credentialField"
            v-model="tokenInput"
            :readonly="loginBusy"
            type="password"
            autocomplete="off"
            required
            :placeholder="loginMethod === 'password' ? '输入管理员密码' : '输入兼容 Token'"
          />
          <p v-if="error" class="message error" role="alert">{{ error }}</p>
          <p v-if="notice" class="message" role="status">{{ notice }}</p>
          <button
            class="button primary"
            :aria-busy="loginBusy"
            :disabled="loginBusy || !tokenInput.trim()"
          >
            {{ loginBusy ? "登录中…" : "登录" }}<Icon name="arrow" :size="18" />
          </button>
        </form>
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
      @home="logout('', true)"
      @expired="expireSession"
    />
  </div>
</template>
