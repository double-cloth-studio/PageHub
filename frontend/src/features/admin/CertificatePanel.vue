<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { request, sessionExpired } from "../../api/client";
import { certificateMethods as methods, type CertificateAction, type CertificateOption, type CertificateStatus, type DeploymentPlan } from "../../models/app";
import Icon from "../../ui/Icon.vue";
import Modal from "../../ui/Modal.vue";

const props = defineProps<{ token: string; busy: boolean }>();
const emit = defineEmits<{ expired: []; certificate: [plan: DeploymentPlan, action: CertificateAction] }>();
const loading = ref(false);
const status = ref<CertificateStatus>();
const modes = { server: "公网直连", tunnel: "内网穿透", local: "本机网关" };
const choosing = ref(false);
const selected = ref<CertificateOption["method"]>();
const stillMissing = ref(false);
const checkButton = ref<HTMLButtonElement>();
const policyButton = ref<HTMLButtonElement>();
const policyBody = ref<HTMLElement>();
const policyAction = ref<HTMLButtonElement>();
const currentIssue = computed(() => status.value?.options?.find(item =>
  item.method === status.value?.method && item.action === "cert-issue" && item.fingerprint));
const choices = computed(() => (status.value?.options ?? []).filter(item => item !== currentIssue.value));
const first = computed(() => !status.value?.not_before && status.value?.options?.some(item => item.action === "cert-issue"));
const policyTitle = computed<string>((previous) => {
  if (!status.value && previous) return previous;
  return first.value && !currentIssue.value ? "选择申领方式" : "切换证书策略";
});
const choice = computed(() => choices.value.find(item => item.method === selected.value));
function closePolicy() {
  if (!choosing.value) return;
  choosing.value = false;
  selected.value = undefined;
  stillMissing.value = false;
  // 重新检查失败时，原先打开弹窗的按钮会被移除。
  void nextTick(() => (policyButton.value ?? checkButton.value)?.focus({ preventScroll: true }));
}
async function recheck() {
  stillMissing.value = false;
  await inspect();
  if (!choosing.value) return;
  stillMissing.value = !!choice.value?.needs_material;
  await nextTick();
  policyAction.value?.focus({ preventScroll: true });
}
watch([choice, stillMissing], ([item]) => {
  const body = policyBody.value;
  if (!item || !body) return;
  // 矮屏尽量露出下方说明，同时让选中行留在可视区。
  const row = body.querySelector("input:checked")?.parentElement;
  if (row) body.scrollTop = row.offsetTop;
}, { flush: "post" });
function note(target: CertificateOption) {
  const cert = status.value;
  if (!cert) return "";
  if (target.method === "sakura") return "请先在 SakuraFrp 开启自动 HTTPS，把解密后的 HTTP 转发至公开网关。证书由提供方签发和续期。";
  if (target.method === "external") return "请先在外部代理配置可信证书并转发 HTTP 至公开网关。切换后将停止回环 HTTPS。";
  if (target.method === "auto") return "请确保公网 80 或 443 端口可用于域名或 IP 验证。Caddy 会复用已有证书，缺少时自动申领。";
  const routing = cert.mode === "tunnel" ? `请关闭 frpc 自动 HTTPS 和 Proxy Protocol，将 TCP 透传至 127.0.0.1:${cert.port}。`
    : cert.mode === "local" ? `仅监听 127.0.0.1:${cert.port}，如需对外访问，请配置代理透传 TLS。` : "";
  return routing + (target.method === "import" ? "导入证书需手动更新。" : "Caddy 优先复用已有证书，缺少时通过 DNS-01 申领。");
}
const error = ref("");
const checked = ref("");
const controller = new AbortController();
const format = new Intl.DateTimeFormat("zh-CN", {
  year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false,
});
function date(value: string) {
  const timestamp = Date.parse(value);
  return Number.isNaN(timestamp) ? "时间未知" : format.format(timestamp);
}
const endpoint = ({ domain, port }: CertificateStatus) => `${domain.includes(":") ? "[" + domain + "]" : domain}:${port}`;

// 事件接口只有脱敏文案，图标仅用于辅助阅读，不参与证书校验和续期判断。
function eventMarker(message: string) {
  if (message.includes("失败")) return { state: "error", icon: "close" };
  if (message.includes("异常")) return { state: "partial", icon: "alert" };
  if (message.endsWith("成功")) return { state: "healthy", icon: "check" };
  return { state: "unknown", icon: "clock" };
}
const events = computed(() => status.value?.events?.map(event => ({ ...event, ...eventMarker(event.message) })));

async function inspect() {
  if (loading.value) return;
  loading.value = true;
  error.value = "";
  try {
    status.value = await request<CertificateStatus>("/admin/api/certificate", props.token, "GET", controller.signal);
    if (!choice.value) selected.value = undefined;
    if (!choices.value.length) closePolicy();
    checked.value = new Date().toLocaleTimeString("zh-CN");
  } catch (cause) {
    if (controller.signal.aborted) return;
    if (sessionExpired(cause)) return emit("expired");
    status.value = undefined;
    error.value = "暂时无法读取证书，请检查入口配置和 Runner。";
  } finally {
    loading.value = false;
  }
}
function renew() {
  const cert = status.value;
  if (!cert?.can_renew || !cert.fingerprint) return;
  emit("certificate", {
    sha256: cert.fingerprint,
    changes: [{ id: "self", action: "cert-renew", path: endpoint(cert) }],
  }, "cert-renew");
}
async function review(target: CertificateOption) {
  const cert = status.value;
  if (!cert || !target?.fingerprint || loading.value || props.busy) return;
  if (choosing.value) {
    closePolicy();
    // 先让选择框把焦点还给入口按钮，再由维护确认框接管。
    await nextTick();
  }
  emit("certificate", {
    sha256: target.fingerprint,
    certificate: { method: target.method, current: methods[cert.method], target: methods[target.method], note: note(target) },
    changes: [{ id: "self", action: target.action, path: endpoint(cert) }],
  }, target.action);
}
onMounted(inspect);
watch(() => props.busy, (busy) => {
  if (!busy) {
    closePolicy();
    void inspect();
  }
});
onBeforeUnmount(() => controller.abort());
</script>

<template>
  <section class="certificate" aria-label="HTTPS 证书" :aria-busy="loading">
    <header>
      <h2><Icon name="lock" :size="18" />HTTPS 证书</h2>
      <button ref="checkButton" class="text-button" :disabled="loading || busy" @click="inspect">
        <Icon name="reset" :size="15" />{{ loading ? "检查中…" : "检查证书" }}
      </button>
    </header>
    <p v-if="error || (status?.warning && !first)" class="message error" role="alert">
      <Icon name="alert" :size="16" />{{ error || status?.warning }}
    </p>
    <template v-if="status">
      <div class="overview">
        <div>
          <div class="endpoint">
            <code>{{ endpoint(status) }}</code>
            <span v-if="status.verified" class="valid"><Icon name="check" :size="15" />系统信任链通过</span>
            <span v-else-if="first" class="pending"><Icon name="clock" :size="15" />未取得证书</span>
          </div>
          <p v-if="first" class="hint" role="status">{{ status.warning }}</p>
          <div v-if="status.not_before && status.not_after" class="validity">
            <span>生效</span>
            <time :datetime="status.not_before">{{ date(status.not_before) }}</time>
            <span>到期</span>
            <time :datetime="status.not_after">{{ date(status.not_after) }}</time>
          </div>
        </div>
        <div v-if="status.days != null" class="remaining">
          <span class="muted">剩余时间</span>
          <strong v-if="status.days < 0" class="error">已过期</strong>
          <strong v-else-if="status.days === 0">不足 1 天</strong>
          <span v-else><strong>{{ status.days }}</strong> 天</span>
        </div>
      </div>
      <dl>
        <div><dt>部署方式</dt><dd>{{ modes[status.mode] }}</dd></div>
        <div><dt>管理方式</dt><dd>{{ methods[status.method] }}</dd></div>
        <div v-if="status.not_before && status.not_after">
          <dt>签发机构</dt><dd>{{ status.issuer || "未提供" }}</dd>
        </div>
        <div v-if="status.method !== 'http'">
          <dt>自动续期</dt>
          <dd v-if="status.automatic">Caddy 管理{{ status.can_renew ? " · 已进入续期窗口" : "" }}</dd>
          <dd v-else-if="status.method === 'import'">关闭，到期前请用 <code>pagehub cert import</code> 更新</dd>
          <dd v-else>由外部服务负责，请在提供方确认续期状态</dd>
        </div>
        <div v-if="status.automatic && status.not_before">
          <dt>最近续期</dt>
          <dd v-if="status.last_renewal">
            {{ status.last_renewal.message }}
            <time :datetime="status.last_renewal.at">{{ date(status.last_renewal.at) }}</time>
          </dd>
          <dd v-else class="muted">暂无记录</dd>
        </div>
      </dl>
      <p v-if="status.method === 'http'" class="hint">当前地址使用 HTTP。请先在主机将公开地址配置为 HTTPS 域名，再检查证书并选择策略。</p>
      <template v-else>
        <div class="actions">
          <button v-if="currentIssue" class="button primary" :disabled="loading || busy" @click="review(currentIssue)">
            <Icon name="lock" :size="16" />首次申领证书
          </button>
          <button v-if="status.can_renew && status.fingerprint" class="button" :disabled="loading || busy" @click="renew">手动续期</button>
          <button v-if="choices.length" ref="policyButton" class="button" :class="{ primary: first && !currentIssue }"
            aria-haspopup="dialog" :disabled="loading || busy" @click="choosing = true">
            <Icon name="settings" :size="16" />{{ policyTitle }}
          </button>
        </div>
        <p v-if="!choices.length && !currentIssue" class="hint">没有其他可用策略，请核对公开域名和 HTTPS 端口。</p>
        <span class="muted">
          <Icon name="clock" :size="15" />{{ status.method === 'external' || status.method === 'sakura' ? "对外地址" : "本机 Caddy" }} · 最近检查 {{ checked }}
        </span>
      </template>
      <details v-if="events?.length" open>
        <summary>
          <Icon name="history" :size="17" />近期证书事件
          <span class="count">{{ events.length }} 条</span>
          <span class="privacy"><Icon name="hidden" :size="14" />已脱敏</span>
          <Icon name="down" :size="16" />
        </summary>
        <ol :key="events[0].at" aria-label="证书事件，按时间倒序" :tabindex="events.length > 4 ? 0 : undefined">
          <li v-for="event in events" :key="event.at" :data-state="event.state">
            <span class="marker"><Icon :name="event.icon" :size="15" /></span>
            <span>{{ event.message }}</span>
            <time :datetime="event.at">{{ date(event.at) }}</time>
          </li>
        </ol>
      </details>
    </template>
    <Modal v-if="choosing" class="policy" :label="policyTitle" dismissible @close="closePolicy">
      <div class="panel-heading">
        <h2>{{ policyTitle }}</h2>
        <button class="icon-button" aria-label="关闭策略选择" @click="closePolicy"><Icon name="close" /></button>
      </div>
      <div ref="policyBody" class="policy-body" :aria-busy="loading">
        <template v-if="status">
          <div class="policy-site">
            <Icon name="lock" :size="15" /><code>{{ endpoint(status) }}</code>
            <span>{{ modes[status.mode] }}</span>
          </div>
          <p class="current">当前策略<strong>{{ methods[status.method] }}</strong></p>
          <div class="strategies" role="radiogroup" aria-label="目标策略">
            <label v-for="item in choices" :key="item.method" class="strategy">
              <input v-model="selected" type="radio" name="certificate-policy" :value="item.method"
                :disabled="loading || busy" @change="stillMissing = false" />
              <strong>{{ methods[item.method] }}</strong>
              <span v-if="item.needs_material" class="missing">需准备材料</span>
              <span v-else-if="item.reason" class="missing">暂不可用</span>
              <span v-else-if="item.method === status.method" class="ready">新材料</span>
              <span v-else-if="['auto', 'external', 'sakura'].includes(item.method)">无需材料</span>
              <span v-else class="ready">已准备</span>
            </label>
          </div>
          <div class="strategy-detail" role="status">
            <p v-if="!choice">选择一种策略，查看切换条件和对当前入口的影响。</p>
            <template v-else-if="choice.needs_material">
              <p v-if="stillMissing" class="missing">仍未检测到可用材料，请核对主机上的执行结果。</p>
              <p>{{ choice.method === "import" ? "在部署主机执行，把文件名换成实际的证书链和私钥。" : "在部署主机执行，按提示输入 DNS 凭据。" }}</p>
              <code>sudo pagehub cert stage {{ choice.method === "import" ? "import fullchain.pem private.key" : choice.method }}</code>
            </template>
            <p v-else :class="{ missing: choice.reason }">{{ choice.reason || note(choice) }}</p>
          </div>
        </template>
        <p v-else-if="error" class="message error" role="alert"><Icon name="alert" :size="16" />{{ error }}</p>
        <p v-else role="status">正在检查证书…</p>
      </div>
      <footer>
        <button class="button" @click="closePolicy">取消</button>
        <button v-if="!status || choice?.needs_material" ref="policyAction" class="button primary" :disabled="loading || busy" @click="recheck">
          <Icon name="reset" :size="15" />{{ loading ? "检查中…" : status ? "已准备，重新检查" : "重新检查" }}
        </button>
        <button v-else ref="policyAction" class="button primary" :disabled="loading || busy || !choice?.fingerprint" @click="choice && review(choice)">
          {{ !choice ? "下一步" : choice.action === "cert-issue" ? "用此策略申领" : "核对切换" }}<Icon name="arrow" :size="16" />
        </button>
      </footer>
    </Modal>
  </section>
</template>

<style scoped>
.certificate { grid-column: 1; min-width: 0; container-type: inline-size; overflow-wrap: anywhere; }
header, h2, .overview, .endpoint, .valid, .pending, .validity, .actions, .certificate > span, summary, .privacy {
  display: flex;
  align-items: center;
  gap: 8px;
}
header { justify-content: space-between; flex-wrap: wrap; }
h2 { font-size: 17px; gap: 12px; }
.message, .overview, .actions, details { margin-top: 16px; }
.message { justify-content: start; }
.overview, ol { background: var(--surface); border-radius: var(--radius); }
.overview { justify-content: space-between; padding: 16px; gap: 16px; }
.endpoint { flex-wrap: wrap; gap: 4px 16px; }
.endpoint code { font-size: 15px; font-weight: 600; }
.valid { gap: 4px; color: var(--success); font-size: 13px; }
.pending { gap: 4px; color: var(--warning); font-size: 13px; }
.hint, .certificate > span { margin-top: 12px; font-size: 13px; color: var(--muted); }
.overview .hint { margin-top: 6px; }
.validity, dt, time, .privacy, .count { color: var(--muted); }
.validity { margin-top: 8px; font-size: 13px; }
.validity time + span { margin-left: 8px; }
.remaining {
  display: grid;
  justify-items: center;
  flex: none;
  min-width: 96px;
  padding-left: 16px;
  border-left: 1px solid var(--line);
  font-size: 13px;
}
.remaining strong { font-size: 16px; font-weight: 600; }
.remaining span strong { font-size: 24px; line-height: 1.25; }
dl { display: grid; gap: 12px 24px; margin-top: 20px; }
dl > div { display: grid; grid-template-columns: 4em minmax(0, 1fr); gap: 16px; }
dd, li { word-break: keep-all; text-wrap: balance; }
dd time { display: block; margin-top: 4px; }
.actions { flex-wrap: wrap; gap: 12px; margin-top: 20px; }
.actions:empty { display: none; }
dialog.policy {
  --gutter: clamp(16px, 4vw, 24px);
  width: min(520px, 100vw - 32px);
  overflow: hidden;
}
.policy :deep(.dialog-body) {
  display: flex;
  flex-direction: column;
  padding: 0;
  max-height: calc(100dvh - 36px);
}
.panel-heading, footer { flex: none; align-items: center; gap: 12px; padding: 16px var(--gutter); }
.panel-heading { margin: 0; }
.panel-heading .icon-button { margin: -4px -8px -4px 0; }
.panel-heading h2 { font-size: 20px; }
.policy-body { position: relative; padding: 0 var(--gutter) 20px; overflow: auto; overscroll-behavior: contain; }
.policy-body .message { margin-top: 0; }
.policy-site, .current { display: flex; align-items: center; gap: 8px; font-size: 13px; color: var(--muted); }
.policy-site code { color: var(--fg); }
.policy-site span { flex: none; margin-left: auto; }
.current { margin-top: 6px; gap: 12px; }
.current strong { color: var(--fg); font-weight: 500; }
.strategies {
  margin-block: 18px 14px;
  border: 1px solid var(--edge);
  border-radius: var(--radius);
  overflow: hidden;
  background: var(--sheet);
}
.strategy + .strategy { border-top: 1px solid var(--line); }
.strategy {
  min-height: 52px;
  display: grid;
  grid-template-columns: 16px minmax(0, 1fr) auto;
  align-items: center;
  gap: 12px;
  padding: 12px 16px;
  color: var(--muted);
  cursor: pointer;
  transition: background-color var(--ease);
}
.strategy:hover { background: var(--raised); }
.strategy:has(:checked) { background: var(--hover); }
.strategy:has(:focus-visible) { outline: 2px solid var(--fg); outline-offset: -2px; }
.strategy input {
  width: 16px;
  height: 16px;
  min-height: 0;
  margin: 0;
  padding: 0;
  cursor: inherit;
}
@media (forced-colors: none) {
  .strategy input { appearance: none; background: transparent; border-radius: 50%; }
  .strategy input:checked { border: 5px solid var(--fg); }
}
.strategy strong { color: var(--fg); font-weight: 500; }
.strategy span { font-size: 13px; }
.missing { color: var(--warning); }
.ready { color: var(--success); }
.strategy-detail { min-height: 3.3em; font-size: 13px; color: var(--muted); line-height: 1.65; text-wrap: pretty; }
.strategy-detail code {
  display: block;
  margin-top: 8px;
  padding: 10px 12px;
  background: var(--page);
  color: var(--fg);
  border-radius: var(--radius);
  user-select: all;
}
footer { display: flex; justify-content: flex-end; border-top: 1px solid var(--line); }
@media (max-width: 460px) {
  .strategy { gap: 8px; padding-inline: 10px; }
  .strategy span { font-size: 12px; }
  footer { gap: 8px; }
  footer .button { padding-inline: 12px; }
  footer .primary { flex: 1; }
}
@media (max-height: 640px) {
  .panel-heading, footer { padding-block: 8px; }
  .strategies { margin-block: 10px; }
  .strategy { min-height: 44px; padding-block: 8px; }
  .policy-body { padding-bottom: 12px; }
}
details { border-top: 1px solid var(--line); padding-top: 8px; }
summary {
  min-height: 44px;
  margin-inline: -8px;
  padding-inline: 8px;
  border-radius: var(--radius);
  font-weight: 600;
  list-style: none;
}
summary::-webkit-details-marker { display: none; }
summary:hover { background: var(--surface); }
summary [data-icon="down"] { color: var(--muted); }
details[open] [data-icon="down"] { transform: rotate(180deg); }
.count, .privacy { font-size: 12px; font-weight: 400; }
.count { padding: 0 8px; background: var(--raised); border-radius: var(--radius); }
.privacy { margin-left: auto; gap: 4px; }
ol { margin-top: 4px; padding: 4px 16px; max-height: 296px; overflow: auto; }
ol:focus-visible { outline: 2px solid var(--fg); outline-offset: 3px; }
li {
  position: relative;
  display: grid;
  grid-template-columns: 24px minmax(0, 1fr) auto;
  gap: 12px;
  align-items: center;
  padding-block: 12px;
}
li:not(:last-child)::after {
  content: "";
  position: absolute;
  left: 12px;
  top: 40px;
  bottom: -8px;
  width: 1px;
  background: var(--edge);
}
.marker {
  display: grid;
  place-items: center;
  align-self: start;
  height: 24px;
  border-radius: 50%;
  color: var(--signal, var(--muted));
  background: color-mix(in srgb, currentColor 12%, transparent);
}
@container (min-width: 544px) {
  dl { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  dl > div:last-child:nth-child(odd) { grid-column: 1 / -1; }
}
@container (max-width: 543px) {
  .overview { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
  .remaining {
    display: flex;
    justify-content: space-between;
    align-items: center;
    border: none;
    border-top: 1px solid var(--line);
    padding: 8px 0 0;
  }
  .remaining span strong { font-size: 20px; }
}
@container (max-width: 432px) {
  .overview { padding: 12px; }
  .validity { display: grid; grid-template-columns: auto 1fr; gap: 4px 12px; }
  .validity time + span { margin-left: 0; }
  dl > div { gap: 12px; }
  .actions { gap: 8px; }
  .actions button { width: 100%; min-height: 44px; }
  ol { padding-inline: 12px; }
  li { grid-template-columns: 24px minmax(0, 1fr); gap: 4px 12px; }
  li time { grid-column: 2; font-size: 12px; }
}
</style>
