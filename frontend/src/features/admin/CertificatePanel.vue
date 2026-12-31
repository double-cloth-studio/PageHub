<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { request, sessionExpired } from "../../api/client";
import { certificateMethods as methods, type CertificateAction, type CertificateOption, type CertificateStatus, type DeploymentPlan } from "../../models/app";
import Icon from "../../ui/Icon.vue";

const props = defineProps<{ token: string; busy: boolean }>();
const emit = defineEmits<{ expired: []; certificate: [plan: DeploymentPlan, action: CertificateAction] }>();
const loading = ref(false);
const status = ref<CertificateStatus>();
const modes = { server: "公网直连", tunnel: "内网穿透", local: "本机网关" };
const icons = { auto: "site", external: "external", sakura: "network", import: "upload", cloudflare: "site", alidns: "site", tencentcloud: "site" };
const choosing = ref(false);
const selected = ref("");
const currentIssue = computed(() => status.value?.options?.find(item =>
  item.method === status.value?.method && item.action === "cert-issue" && item.fingerprint));
const choices = computed(() => (status.value?.options ?? []).filter(item => item !== currentIssue.value));
const first = computed(() => !status.value?.not_before && status.value?.options?.some(item => item.action === "cert-issue"));
function note(target: CertificateOption) {
  const cert = status.value;
  if (!cert) return "";
  if (target.method === "sakura") return "请先在 SakuraFrp 开启自动 HTTPS，把解密后的 HTTP 转发至公开网关。证书由提供方签发和续期。";
  if (target.method === "external") return "请先在外部代理配置可信证书并转发 HTTP 至公开网关。切换后将停止回环 HTTPS。";
  if (target.method === "auto") return "请确保公网 80 或 443 端口可用于域名或 IP 验证。Caddy 会复用已有证书，缺少时自动申领。";
  const routing = cert.mode === "tunnel" ? `请关闭 frpc 自动 HTTPS 和 Proxy Protocol，原样转发 TCP 至 127.0.0.1:${cert.port}。`
    : cert.mode === "local" ? `仅监听 127.0.0.1:${cert.port}，如需对外访问，请配置代理透传 TLS。` : "";
  return routing + (target.method === "import" ? "导入证书需手动更新。" : "Caddy 使用 DNS-01 验证，已有证书可复用，否则自动申领。");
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
    if (!choices.value.some(item => item.method === selected.value)) selected.value = "";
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
function review(target: CertificateOption) {
  const cert = status.value;
  if (!cert || !target?.fingerprint || loading.value || props.busy) return;
  emit("certificate", {
    sha256: target.fingerprint,
    certificate: { method: target.method, current: methods[cert.method], target: methods[target.method], note: note(target) },
    changes: [{ id: "self", action: target.action, path: endpoint(cert) }],
  }, target.action);
}
onMounted(inspect);
watch(() => props.busy, (busy) => {
  if (!busy) {
    choosing.value = false;
    selected.value = "";
    void inspect();
  }
});
onBeforeUnmount(() => controller.abort());
</script>

<template>
  <section class="certificate" aria-label="HTTPS 证书" :aria-busy="loading">
    <header>
      <h2><Icon name="lock" :size="18" />HTTPS 证书</h2>
      <button class="text-button" :disabled="loading || busy" @click="inspect">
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
          <button v-if="choices.length" class="button toggle" :class="{ primary: first && !currentIssue }" :aria-expanded="choosing"
            aria-controls="certificate-options" :disabled="loading || busy" @click="choosing = !choosing">
            <Icon name="settings" :size="16" />{{ first && !currentIssue ? "选择申领方式" : "切换证书策略" }}<Icon :name="choosing ? 'up' : 'down'" :size="15" />
          </button>
        </div>
        <div v-if="choices.length" v-show="choosing" id="certificate-options" class="policy">
          <div v-for="item in choices" :key="item.method" class="strategy">
            <button class="strategy-row" :aria-expanded="selected === item.method" :aria-controls="'policy-' + item.method"
              :disabled="loading || busy" @click="selected = selected === item.method ? '' : item.method">
              <Icon :name="icons[item.method]" :size="17" />
              <strong>{{ methods[item.method] }}</strong>
              <span v-if="item.needs_material" class="missing">需准备材料</span>
              <span v-else-if="item.reason" class="missing">暂不可用</span>
              <span v-else-if="item.method === status.method" class="ready">新材料</span>
              <span v-else-if="['auto', 'external', 'sakura'].includes(item.method)">无需材料</span>
              <span v-else class="ready">已准备</span>
              <Icon :name="selected === item.method ? 'up' : 'down'" :size="15" />
            </button>
            <div v-show="selected === item.method" :id="'policy-' + item.method" class="strategy-detail">
              <template v-if="item.needs_material">
                <p>{{ item.method === "import" ? "在部署主机执行，把文件名换成实际的证书链和私钥。" : "在部署主机执行，按提示输入 DNS 凭据。" }}</p>
                <code>sudo pagehub cert stage {{ item.method === "import" ? "import fullchain.pem private.key" : item.method }}</code>
                <button class="text-button" :disabled="loading || busy" @click="inspect"><Icon name="reset" :size="15" />{{ loading ? "检查中…" : "已准备，重新检查" }}</button>
              </template>
              <p v-else-if="item.reason">{{ item.reason }}</p>
              <template v-else>
                <p>{{ note(item) }}</p>
                <button class="button primary" :disabled="loading || busy || !item.fingerprint" @click="review(item)">
                  {{ item.action === "cert-issue" ? "用此策略申领" : "核对切换" }}<Icon name="arrow" :size="16" />
                </button>
              </template>
            </div>
          </div>
        </div>
        <p v-else-if="!currentIssue" class="hint">没有其他可用策略，请核对公开域名和 HTTPS 端口。</p>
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
.toggle[aria-expanded="true"] { border-color: var(--muted); }
.policy { margin-top: 12px; border-block: 1px solid var(--line); }
.strategy + .strategy { border-top: 1px solid var(--line); }
.strategy-row {
  width: 100%;
  min-height: 52px;
  display: grid;
  grid-template-columns: 20px minmax(0, 1fr) auto 16px;
  align-items: center;
  gap: 12px;
  padding: 12px 8px;
  text-align: left;
  color: var(--muted);
  border-radius: var(--radius);
}
.strategy-row strong { color: var(--fg); font-weight: 500; }
.strategy-row:hover, .strategy-row[aria-expanded="true"] { background: var(--surface); color: var(--fg); }
.strategy-row span { font-size: 13px; }
.missing { color: var(--warning); }
.ready { color: var(--success); }
.strategy-detail { padding: 8px 8px 16px 40px; display: grid; justify-items: start; gap: 12px; }
.strategy-detail p { color: var(--muted); line-height: 1.65; }
.strategy-detail code { padding: 10px 12px; background: var(--page); border-radius: var(--radius); user-select: all; }
.strategy-detail .text-button { margin: -4px 0 -4px -12px; }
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
  .strategy-row { gap: 8px; padding-inline: 4px; }
  .strategy-row span { font-size: 12px; }
  .strategy-detail { padding: 8px 4px 16px; }
  .strategy-detail .button { width: 100%; }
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
