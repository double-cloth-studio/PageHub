<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import { request, sessionExpired } from "../../api/client";
import type { CertificateStatus, DeploymentPlan } from "../../models/app";
import Icon from "../../ui/Icon.vue";

const props = defineProps<{ token: string; busy: boolean }>();
const emit = defineEmits<{ expired: []; renew: [plan: DeploymentPlan] }>();
const methods = {
  http: "仅本地 HTTP", external: "外部反向代理", sakura: "SakuraFrp 托管",
  auto: "Caddy 自动 HTTPS", import: "导入证书",
  alidns: "DNS-01 · 阿里云", tencentcloud: "DNS-01 · 腾讯云 DNSPod", cloudflare: "DNS-01 · Cloudflare",
};
const loading = ref(false);
const status = ref<CertificateStatus>();
const error = ref("");
const checked = ref("");
const controller = new AbortController();
const date = (value: string) => new Date(value).toLocaleString("zh-CN", { hour12: false });
const endpoint = ({ domain, port }: CertificateStatus) => `${domain.includes(":") ? "[" + domain + "]" : domain}:${port}`;

async function inspect() {
  if (loading.value) return;
  loading.value = true;
  error.value = "";
  try {
    status.value = await request<CertificateStatus>("/admin/api/certificate", props.token, "GET", controller.signal);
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
  emit("renew", {
    sha256: cert.fingerprint,
    changes: [{ id: "self", action: "cert-renew", path: endpoint(cert) }],
  });
}
onMounted(inspect);
watch(() => props.busy, (busy) => { if (!busy) void inspect(); });
onBeforeUnmount(() => controller.abort());
</script>

<template>
  <section class="certificate" aria-label="HTTPS 证书" :aria-busy="loading">
    <header>
      <h2><Icon name="site" :size="18" />HTTPS 证书</h2>
      <button v-if="status?.method !== 'http'" class="text-button" :disabled="loading || busy" @click="inspect">
        <Icon name="reset" :size="15" />{{ loading ? "检查中…" : "检查证书" }}
      </button>
    </header>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <template v-if="status">
      <div class="endpoint">
        <code>{{ endpoint(status) }}</code>
        <span v-if="status.verified" class="valid"><Icon name="check" :size="15" />系统信任链通过</span>
      </div>
      <p v-if="status.warning" class="error" role="alert">{{ status.warning }}</p>
      <dl>
        <dt>管理方式</dt><dd>{{ methods[status.method] }}</dd>
        <template v-if="status.not_before && status.not_after">
          <dt>签发机构</dt><dd>{{ status.issuer || "未提供" }}</dd>
          <dt>有效期</dt><dd>{{ date(status.not_before) }} 至 {{ date(status.not_after) }}</dd>
          <dt>剩余时间</dt><dd>{{ (status.days ?? 0) < 0 ? "已过期" : status.days + " 天" }}</dd>
        </template>
        <template v-if="status.method !== 'http'">
          <dt>自动续期</dt>
          <dd v-if="status.automatic">由 Caddy 管理{{ status.can_renew ? "，已进入续期窗口" : "" }}</dd>
          <dd v-else-if="status.method === 'import'">关闭，到期前请用 <code>pagehub cert import</code> 更新</dd>
          <dd v-else>由外部服务负责，请在提供方确认续期状态</dd>
          <template v-if="status.automatic">
            <dt>最近续期</dt>
            <dd>{{ status.last_renewal ? date(status.last_renewal.at) + " · " + status.last_renewal.message : "暂无记录" }}</dd>
          </template>
        </template>
      </dl>
      <div v-if="status.method !== 'http'" class="actions">
        <span class="muted">{{ status.mode === 'local' || status.method === 'sakura' ? "对外地址" : "本机 Caddy" }} · {{ checked }} 检查</span>
        <button v-if="status.can_renew && status.fingerprint" class="button" :disabled="loading || busy" @click="renew">手动续期</button>
      </div>
      <details v-if="status.events?.length">
        <summary>近期证书事件（已脱敏）</summary>
        <p v-for="(event, index) in status.events" :key="index"><time>{{ date(event.at) }}</time> {{ event.message }}</p>
      </details>
    </template>
  </section>
</template>

<style scoped>
.certificate { grid-column: 1; min-width: 0; overflow-wrap: anywhere; }
header, h2, .endpoint, .actions, .valid { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
header, .endpoint, .actions { justify-content: space-between; }
h2 { font-size: 17px; }
.endpoint, dl, .actions, details { margin-top: 16px; }
.endpoint { background: var(--surface); padding: 12px 14px; border-radius: var(--radius); }
.valid { color: var(--success); font-size: 13px; }
dl { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 8px 16px; line-height: 1.6; font-size: 14px; }
dt, time { color: var(--muted); }
dd { margin: 0; }
.actions, details, p { font-size: 13px; }
details { padding-top: 14px; border-top: 1px solid var(--line); }
summary { cursor: pointer; }
p { margin-top: 10px; line-height: 1.6; }
</style>
