<script setup lang="ts">
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { gsap } from "gsap";
import SnakeWorld from "./features/snake/SnakeWorld.vue";
import ProjectUniverse from "./features/projects/ProjectUniverse.vue";
import DanmakuPanel from "./features/social/DanmakuPanel.vue";
import type { Message } from "./features/social/messages";
import Icon from "./ui/Icon.vue";
import { defaultPresentation, type Presentation } from "./models/presentation";
import { stateLabels } from "./models/app";
import type { Direction } from "./features/snake/engine";
import AppCatalog from "./features/app-catalog/AppCatalog.vue";
import { loadCatalog, refreshStatuses, request, sessionExpired } from "./api/client";
import type { AppEntry } from "./models/app";

const AdminDashboard = defineAsyncComponent(() => import("./features/admin/AdminDashboard.vue"));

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
const world = ref<InstanceType<typeof SnakeWorld>>();
const universe = ref<InstanceType<typeof ProjectUniverse>>();
const hero = ref<HTMLElement>();
const flights = ref<HTMLElement>();
const dock = ref<HTMLElement>();
const credentialField = ref<HTMLInputElement>();
const authClose = ref<HTMLButtonElement>();
const editing = ref(false);
const dockHeight = ref(80);
let dockObserver: ResizeObserver;
const loginBusy = ref(false);
const loginMethod = ref("password");
const showCatalog = ref(false);
const score = ref(0);
const speed = ref(8);
const desktop = ref(false);
const sources = ref<
  { x: number; y: number; width: number; height: number; color: string }[]
>([]);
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
const reducedMotion = matchMedia("(prefers-reduced-motion: reduce)");
const adminMode = /^\/admin\/?$/.test(window.location.pathname);
const apps = ref<AppEntry[]>([]);
const tokenInput = ref("");
const token = ref("");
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
const modalOpen = computed(() => authOpen.value || editing.value);
watch(authOpen, (open) => {
  if (open) (credentialField.value ?? authClose.value)?.focus();
}, { flush: "post" });

let probes: AbortController | undefined;
const healthy = computed(
  () => visibleApps.value.filter((app) => app.state === "healthy").length,
);

async function refresh(force = false) {
  if (disposed || (adminMode && !token.value) || (loading.value && !force)) return;
  probes?.abort();
  probes = new AbortController();
  const { signal } = probes;
  loading.value = true;
  try {
    const catalog = await loadCatalog(token.value, signal);
    if (signal.aborted) return;
    catalogError.value = "";
    snapshot.value = catalog.snapshot;
    apps.value = catalog.entries;
    if (!catalog.snapshot) await refreshStatuses(apps.value, token.value, signal);
    if (!signal.aborted)
      lastUpdated.value = new Date().toLocaleTimeString("zh-CN", {
        hour: "2-digit",
        minute: "2-digit",
        second: "2-digit",
      });
  } catch (cause) {
    if (signal.aborted) return;
    if (token.value && sessionExpired(cause))
      expireSession();
    else catalogError.value = cause instanceof Error ? cause.message : "应用清单加载失败";
  } finally {
    if (!signal.aborted) loading.value = false;
  }
}

async function login() {
  const credential = tokenInput.value.trim();
  if (!credential || loginBusy.value) return;
  error.value = "";
  notice.value = "";
  loginBusy.value = true;
  let auth = credential;
  try {
    if (loginMethod.value === "password") {
      const session = await request<{ csrf: string }>(
        "/admin/api/session", "", "POST", lifetime.signal, { password: credential },
      );
      auth = `session:${session.csrf}`;
    }
    // 以管理员资料读取验证两种凭据，避免提前展示控制面或重复拉取清单。
    const profile = await request<Presentation>("/admin/api/portal", auth, "GET", lifetime.signal);
    if (disposed) return;
    settings.value = profile;
    token.value = auth;
    tokenInput.value = "";
    mode.value = "ADMIN_PROJECTS";
    void refresh(true);
  } catch (cause) {
    if (disposed) return;
    error.value = cause instanceof Error ? cause.message : "连接失败";
    if (auth !== credential) {
      try {
        await request("/admin/api/session/logout", auth, "POST", lifetime.signal);
      } catch {
        error.value += "，未能确认服务器会话已注销";
      }
    }
  } finally {
    loginBusy.value = false;
  }
}

function expireSession() {
  void logout("管理会话已过期，请重新登录。");
}

async function logout(message = "") {
  const previous = token.value;
  if (!previous) return;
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
  editing.value = false;
  showCatalog.value = false;
  busy.value = {};
  loading.value = false;
  mode.value = "ADMIN_AUTH_ENTRY";
  if (!previous.startsWith("session:") || message) return;
  loginBusy.value = true;
  try {
    await request("/admin/api/session/logout", previous, "POST", lifetime.signal);
  } catch {
    error.value = "本机凭据已清除，未能确认服务器会话已注销。";
  } finally {
    loginBusy.value = false;
  }
}

async function loadPresentation() {
  try {
    settings.value = await request<Presentation>("/_pagehub/api/portal", "", "GET", lifetime.signal);
  } catch {
    /* 保留编译内资料，目录接口独立可用。 */
  }
}
function fallbackAvatar(event: Event) {
  const image = event.target as HTMLImageElement;
  if (image.getAttribute("src") !== "/assets/avatar.webp")
    image.src = "/assets/avatar.webp";
}

function avatarClick() {
  const now = Date.now();
  clicks = [...clicks.filter((time) => now - time < 2000), now];
  if (clicks.length >= 5) {
    clicks = [];
    transition?.kill();
    panel.value = "";
    mode.value = "ADMIN_AUTH_ENTRY";
  }
}
function openProjects() {
  if (mode.value !== "HOME_AUTO") return;
  panel.value = "";
  mode.value = "TRANSITION_TO_PROJECTS";
  history.pushState({ pagehub: "projects" }, "", "#projects");
  transition?.kill();
  transition = gsap.timeline({
    onComplete: () => {
      mode.value = "PROJECTS_VIEW";
    },
  });
  transition.to(hero.value!, {
    opacity: 0,
    scale: 0.94,
    duration: reducedMotion.matches ? 0 : 0.22,
    ease: "power2.in",
  });
}
function navigateHome(event: MouseEvent) {
  if (
    adminMode ||
    event.ctrlKey ||
    event.metaKey ||
    event.shiftKey ||
    event.altKey
  )
    return;
  event.preventDefault();
  if (mode.value === "HOME_AUTO") panel.value = "";
  else void home();
}
async function home(fromHistory = false) {
  if (
    mode.value === "TRANSITION_FROM_PROJECTS" ||
    mode.value === "TRANSITION_TO_HOME"
  )
    return;
  if (
    inProjects.value &&
    !fromHistory &&
    history.state?.pagehub === "projects"
  ) {
    history.back();
    return;
  }
  transition?.kill();
  const returnTo = inProjects.value ? ".launch-button" : authOpen.value ? ".avatar-button" : "";
  if (inProjects.value) {
    mode.value = "TRANSITION_FROM_PROJECTS";
    await universe.value?.leave();
    if (disposed) return;
  }
  mode.value = "TRANSITION_TO_HOME";
  await nextTick();
  if (disposed) return;
  world.value?.restoreSources();
  panel.value = "";
  world.value?.automatic();
  transition = gsap.timeline({
    onComplete: () => {
      mode.value = "HOME_AUTO";
      if (returnTo) void nextTick(() => hero.value?.querySelector<HTMLElement>(returnTo)?.focus());
    },
  });
  transition.to(
    hero.value?.querySelectorAll(".hero-group") ?? [],
    {
      x: 0,
      y: 0,
      opacity: 1,
      duration: reducedMotion.matches ? 0 : 0.55,
      ease: "power3.inOut",
      stagger: reducedMotion.matches ? 0 : 0.035,
      overwrite: true,
    },
    0,
  );
  transition.to(hero.value!, { opacity: 1, scale: 1, duration: reducedMotion.matches ? 0 : 0.4 }, 0);
}
function updateGame(
  gameMode: string,
  currentScore: number,
  currentSpeed: number,
) {
  score.value = currentScore;
  speed.value = currentSpeed;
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
  desktop.value = matchMedia(
    "(hover: hover) and (pointer: fine) and (min-width: 768px)",
  ).matches;
  if (!desktop.value && isGame.value) {
    home();
    notice.value = "已返回自动浏览模式";
  }
}
function keyboard(event: KeyboardEvent) {
  if (event.key === "Escape" && !event.isComposing) {
    if (panel.value) { panel.value = ""; return; }
    if (!adminMode && mode.value === "ADMIN_AUTH_ENTRY") { void home(); return; }
  }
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
  if (event.key === "Escape" && inProjects.value) {
    home();
    return;
  }
  if (!desktop.value || (!isGame.value && mode.value !== "HOME_AUTO")) return;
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
    if (mode.value === "HOME_AUTO") {
      mode.value = "GAME_RUNNING";
      world.value?.start(direction);
      const groups = hero.value!.querySelectorAll<HTMLElement>(".hero-group");
      gsap.to(groups[0]!, {
        x: -innerWidth * 0.36,
        y: -innerHeight * 0.19,
        opacity: 0.35,
        duration: reducedMotion.matches ? 0 : 0.6,
        ease: "power3.inOut",
      });
      gsap.to(groups[1]!, {
        x: innerWidth * 0.3,
        y: -innerHeight * 0.25,
        opacity: 0.25,
        duration: reducedMotion.matches ? 0 : 0.6,
        ease: "power3.inOut",
      });
      gsap.to(groups[2]!, {
        y: innerHeight * 0.28,
        opacity: 0.2,
        duration: reducedMotion.matches ? 0 : 0.6,
        ease: "power3.inOut",
      });
    } else if (mode.value === "GAME_RUNNING") world.value?.turn(direction);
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
  if (inProjects.value) home(true);
}
function visibility() {
  if (document.hidden && mode.value === "GAME_RUNNING") world.value?.pause();
}
function fly(message: Message) {
  if (
    isGame.value ||
    matchMedia("(prefers-reduced-motion: reduce)").matches ||
    !flights.value ||
    document.hidden ||
    flights.value.children.length >= 2
  )
    return;
  const line = document.createElement("span");
  line.textContent = message.content;
  line.className = "danmaku-message";
  line.style.top = `${12 + Math.floor(Math.random() * 2) * 12}%`;
  flights.value.appendChild(line);
  gsap.fromTo(
    line,
    { x: innerWidth },
    {
      x: -Math.max(400, line.offsetWidth),
      duration: 16,
      ease: "none",
      onComplete: () => line.remove(),
    },
  );
}
onMounted(() => {
  gsap.set(hero.value!, { x: 0, y: 0, xPercent: -50, yPercent: -50 });
  dockObserver = new ResizeObserver(() => {
    dockHeight.value = dock.value?.getBoundingClientRect().height ?? 80;
  });
  dockObserver.observe(dock.value!);
  checkDesktop();
  window.addEventListener("keydown", keyboard);
  window.addEventListener("resize", checkDesktop);
  window.addEventListener("popstate", popstate);
  document.addEventListener("visibilitychange", visibility);
  if (adminMode) mode.value = "ADMIN_AUTH_ENTRY";
  if (location.hash === "#projects")
    history.replaceState(null, "", location.pathname);
  if (!adminMode) {
    void loadPresentation();
    void refresh();
  }
  timer = setInterval(() => {
    if (!document.hidden && !Object.keys(busy.value).length) void refresh();
  }, 30_000);
});
onBeforeUnmount(() => {
  dockObserver?.disconnect();
  window.removeEventListener("keydown", keyboard);
  window.removeEventListener("resize", checkDesktop);
  window.removeEventListener("popstate", popstate);
  document.removeEventListener("visibilitychange", visibility);
  transition?.kill();
  if (hero.value) gsap.killTweensOf(hero.value);
  if (hero.value) gsap.killTweensOf(hero.value.querySelectorAll(".hero-group"));
  if (flights.value) gsap.killTweensOf(flights.value.children);
  disposed = true;
  lifetime.abort();
  probes?.abort();
  clearInterval(timer);
});
</script>

<template>
  <div
    class="portal-shell"
    :style="{ '--dock-height': `${dockHeight}px` }"
    :class="{ 'game-active': isGame, 'projects-active': inProjects }"
  >
    <SnakeWorld
      ref="world"
      :active="!inProjects && mode !== 'TRANSITION_TO_HOME'"
      @change="updateGame"
      @layout="inProjects && (sources = world?.sources(sources.length) ?? [])"
    />
    <div ref="flights" class="danmaku-layer" aria-hidden="true"></div>
    <header class="site-header" :inert="modalOpen">
      <a class="brand" href="/" aria-label="PageHub 首页" @click="navigateHome"
        ><span class="brand-mark"
          ><span></span><span></span><span></span><span></span></span
        >PageHub</a
      ><span class="header-caption mono">{{
        adminMode ? "LOCAL ADMIN" : "A SMALL CORNER OF THE INTERNET"
      }}</span>
    </header>
    <main
      v-show="!inProjects && !adminMode"
      :inert="authOpen || isGame"
      ref="hero"
      class="home-hero"
      :class="{ 'is-playing': isGame }"
    >
      <div class="hero-group avatar-group">
        <button
          class="avatar-button"
          aria-label="工作室头像"
          @click="avatarClick"
        >
          <img
            :src="settings.profile.avatarPath"
            width="100"
            height="100"
            :alt="`${settings.profile.name} 的头像`"
            @error="fallbackAvatar"
          />
        </button>
      </div>
      <div class="hero-group identity-group">
        <h1>{{ settings.profile.name }}<span class="name-dot">.</span></h1>
        <p>{{ settings.profile.signature }}</p>
      </div>
      <div class="hero-group launch-group">
        <button
          class="launch-button"
          :disabled="mode !== 'HOME_AUTO'"
          @click="openProjects"
        >
          <span
            ><span>查看项目</span
            ><span class="mono">EXPLORE PROJECTS</span></span
          ><Icon name="arrow" :size="22" />
        </button>
        <p v-if="desktop" class="keyboard-hint">
          <span class="keycap">↑</span><span class="keycap">←</span
          ><span class="keycap">↓</span><span class="keycap">→</span
          ><span>按方向键，接管这条蛇</span>
        </p>
      </div>
    </main>
    <ProjectUniverse
      v-if="inProjects"
      ref="universe"
      :apps="visibleApps"
      :sources="sources"
      @prepare="sources = world?.sources($event) ?? []"
      @close="home()"
    />
    <section v-if="isGame" class="game-interface" aria-label="桌面贪吃蛇">
      <div class="game-hud">
        <div>
          <span class="hud-label">当前得分</span
          ><strong class="mono">{{ String(score).padStart(3, "0") }}</strong>
        </div>
        <div>
          <span class="hud-label">速度</span
          ><span class="mono">{{ speed }} <small>格 / 秒</small></span>
        </div>
        <button
          class="button"
          :disabled="mode === 'GAME_DEAD' || mode === 'GAME_WON'"
          @click="world?.pause()"
        >
          <Icon
            :name="mode === 'GAME_PAUSED' ? 'play' : 'pause'"
            :size="16"
          />{{ mode === "GAME_PAUSED" ? "继续" : "暂停" }}</button
        ><button class="icon-button" aria-label="退出游戏" @click="home()">
          <Icon name="close" />
        </button>
      </div>
      <div v-if="mode !== 'GAME_RUNNING'" class="game-result">
        <h2>
          {{
            mode === "GAME_DEAD"
              ? "游戏结束"
              : mode === "GAME_WON"
                ? "已通关"
                : "稍作停留。"
          }}
        </h2>
        <p>当前局得分 {{ score }}</p>
        <div>
          <button
            v-if="mode === 'GAME_PAUSED'"
            class="button primary"
            @click="world?.pause()"
          >
            继续游戏<Icon name="play" :size="16" /></button
          ><button class="button" @click="world?.reset(true)">重新开始</button
          ><button class="text-button" @click="home()">返回首页</button>
        </div>
      </div>
      <p class="game-help mono">方向键转向 · Shift + ↑ / ↓ 调速 · Esc 退出</p>
    </section>
    <section v-if="authOpen" class="modal-backdrop">
      <div
        class="auth-panel"
        role="dialog"
        aria-modal="true"
        aria-labelledby="admin-entry-title"
      >
        <div class="panel-heading">
          <Icon name="lock" :size="24" /><button
            v-if="!adminMode"
            ref="authClose"
            class="icon-button"
            aria-label="关闭管理入口"
            @click="home()"
          >
            <Icon name="close" />
          </button>
        </div>
        <h2 id="admin-entry-title">管理员入口</h2>
        <template v-if="adminMode"
          ><p>通过本机受保护的入口连接。凭据仅保存在当前页面内存。</p>
          <form @submit.prevent="login">
            <label for="login-method">验证方式</label
            ><select id="login-method" v-model="loginMethod" :disabled="loginBusy">
              <option value="password">管理员密码</option>
              <option value="token">兼容 Token</option></select
            ><label for="admin-token">管理员凭据</label
            ><input
              id="admin-token"
              ref="credentialField"
              v-model="tokenInput"
              :readonly="loginBusy"
              type="password"
              autocomplete="off"
              required
              placeholder="输入管理员密码或兼容 Token"
            /><button class="button primary" :disabled="loginBusy">
              {{ loginBusy ? "验证中…" : "连接管理端"
              }}<Icon name="arrow" :size="17" />
            </button></form></template
        ><template v-else
          ><p>请通过 SSH 转发访问本机管理页面。</p>
          <code>ssh -L 8091:127.0.0.1:8091 user@server</code
          ><a
            class="button primary"
            href="http://127.0.0.1:8091/admin/"
            target="_blank"
            rel="noopener noreferrer"
            >打开本机管理端<Icon name="external" :size="16" /></a
        ></template>
        <p v-if="error" class="message error" role="alert">{{ error }}</p>
      </div>
    </section>
    <AdminDashboard
      v-if="adminMode && token"
      v-model:editor="editing"
      v-model:settings="settings"
      v-model:error="error"
      v-model:notice="notice"
      v-model:busy="busy"
      :apps="apps"
      :token="token"
      :loading="loading"
      :catalog-error="!!catalogError"
      :refresh="refresh"
      @logout="logout"
      @expired="expireSession"
    />
    <div
      v-if="(error && mode !== 'ADMIN_AUTH_ENTRY') || catalogError || notice || snapshot"
      class="notice-stack"
      :inert="editing"
      role="status"
    >
      <p v-if="error && mode !== 'ADMIN_AUTH_ENTRY'" class="message error">
        {{ error }}<button class="icon-button" aria-label="关闭错误提示" @click="error = ''">
          <Icon name="close" :size="14" />
        </button>
      </p>
      <p v-if="catalogError" class="message error">
        {{ catalogError }}<button class="text-button" :disabled="loading" @click="refresh(true)">重试</button>
      </p>
      <p v-if="notice" class="message">
        {{ notice
        }}<button
          class="icon-button"
          aria-label="关闭通知"
          @click="notice = ''"
        >
          <Icon name="close" :size="14" />
        </button>
      </p>
      <p v-if="snapshot" class="message">静态清单模式 · 实时状态暂不可确认</p>
    </div>
    <aside
      v-if="panel === 'status' && !modalOpen"
      class="side-panel status-panel"
      aria-label="服务状态"
    >
      <div class="panel-heading">
        <div>
          <h2>服务状态</h2>
          <p>
            {{ snapshot ? "暂不可确认" : `${healthy} 个运行正常`
            }}<span v-if="lastUpdated"> · {{ lastUpdated }} 更新</span>
          </p>
        </div>
        <button
          class="icon-button"
          aria-label="关闭服务状态"
          @click="panel = ''"
        >
          <Icon name="close" />
        </button>
      </div>
      <ul class="service-list">
        <li v-for="app in visibleApps" :key="app.id">
          <a :href="app.publicUrl || app.path" target="_blank" rel="noopener">{{ app.name }}</a><span
            class="status"
            :data-state="app.state"
            ><i></i>{{ stateLabels[app.state] }}</span
          >
        </li>
      </ul>
      <p v-if="loading && !visibleApps.length" role="status">正在加载项目…</p>
      <p v-else-if="!visibleApps.length" class="empty-copy">
        暂无可展示的公开项目。
      </p>
      <button class="text-button" :disabled="loading" @click="refresh()">
        {{ loading ? "刷新中…" : "刷新状态"
        }}<Icon name="reset" :size="15" /></button
      ><button class="text-button" @click="showCatalog = !showCatalog">
        {{ showCatalog ? "收起应用列表" : "打开简单应用列表" }}</button
      ><AppCatalog
        v-if="showCatalog"
        :apps="visibleApps"
        :managed="false"
        :busy="{}"
      />
    </aside>
    <DanmakuPanel
      v-if="!adminMode || token"
      :open="panel === 'social' && !modalOpen"
      :token="token"
      @close="panel = ''"
      @message="fly"
      @expired="expireSession"
    />
    <footer :inert="modalOpen" ref="dock" class="bottom-dock">
      <a
        class="github-link"
        :href="settings.profile.githubUrl"
        target="_blank"
        rel="noopener noreferrer"
        ><Icon name="github" :size="18" /><span>double-cloth-studio</span
        ><Icon class="dock-external" name="external" :size="12" /></a
      ><button
        class="service-summary mono"
        :aria-expanded="panel === 'status'"
        @click="panel = panel === 'status' ? '' : 'status'"
      >
        <i :class="{ healthy: healthy > 0 }"></i
        ><span
          >{{ String(healthy).padStart(2, "0") }}
          <span class="muted"
            >/ {{ String(visibleApps.length).padStart(2, "0") }}</span
          >
          ONLINE</span
        ><Icon name="up" :size="13" /></button
      ><button
        class="danmaku-toggle"
        :aria-expanded="panel === 'social'"
        @click="panel = panel === 'social' ? '' : 'social'"
      >
        <span>弹幕</span
        ><Icon :name="panel === 'social' ? 'close' : 'plus'" :size="17" />
      </button>
    </footer>
  </div>
</template>
