<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import Icon from "../../ui/Icon.vue";
import Modal from "../../ui/Modal.vue";
import { isExample, request, sessionExpired } from "../../api/client";
import {
  actionLabels,
  type AppEntry,
  type DeploymentPlan,
  type MaintenanceAction,
} from "../../models/app";

const props = defineProps<{
  app: AppEntry;
  action: MaintenanceAction;
  token: string;
  preview?: DeploymentPlan;
}>();
const emit = defineEmits<{
  close: [];
  expired: [];
  submit: [
    approval: {
      password: string;
      confirm_id: string;
      approved_plan_sha256?: string;
      backup?: string;
    },
  ];
}>();
const plan = ref<DeploymentPlan | undefined>(props.preview);
const change = computed(() => plan.value?.changes.find((item) => item.id === props.app.id));
const target = computed(() => {
  if (updating) return change.value?.target_commit || (loading.value ? "正在读取" : "计划未提供");
  if (props.action === "uninstall") return "移除登记，停止提供服务";
  if (props.action === "rollback") return "上一发行版本（接口未提供提交号）";
  return props.action === "restore" ? "应用版本不变，替换为指定备份的数据" : "保留当前版本";
});
const updating = props.action === "update" || props.action === "update-self";
const loading = ref(updating && !props.preview);
const error = ref("");
const password = ref(isExample ? "example" : "");
const confirmation = ref("");
const backup = ref(isExample && props.action === "restore" ? "diary-example" : "");
const controller = new AbortController();
const ready = computed(
  () =>
    !loading.value &&
    !error.value &&
    password.value.length > 0 &&
    confirmation.value === props.app.id &&
    (!updating || !!plan.value) &&
    (props.action !== "restore" || backup.value.length > 0),
);

async function loadPlan() {
  loading.value = true;
  error.value = "";
  try {
    const result = await request<DeploymentPlan>(
      `/admin/api/apps/${encodeURIComponent(props.app.id)}/plan`,
      props.token,
      "GET",
      controller.signal,
    );
    if (controller.signal.aborted) return;
    if (!result?.sha256 || !result.changes?.some((item) => item.id === props.app.id))
      throw new Error("计划未包含当前目标，请重新读取");
    plan.value = result;
  } catch (cause) {
    if (controller.signal.aborted) return;
    if (sessionExpired(cause)) return emit("expired");
    error.value = cause instanceof Error ? cause.message : "计划读取失败，请重试";
  } finally {
    loading.value = false;
  }
}
function submit() {
  if (!ready.value) return;
  emit("submit", {
    password: password.value,
    confirm_id: confirmation.value,
    approved_plan_sha256: plan.value?.sha256,
    backup: backup.value || undefined,
  });
  password.value = "";
}
onMounted(() => {
  if (updating && !props.preview) void loadPlan();
});
onBeforeUnmount(() => {
  controller.abort();
  password.value = "";
});
</script>

<template>
  <Modal label="维护确认" class="maintenance-panel" @close="emit('close')">
    <div class="panel-heading">
      <h2 id="maintenance-title">{{ actionLabels[action] }} {{ app.name }}</h2>
      <button class="text-button" @click="emit('close')">取消操作</button>
    </div>
    <dl class="facts">
      <dt>操作目标</dt>
      <dd>
        {{ app.name }} · <code>{{ app.id }}</code>
      </dd>
      <dt>{{ action === "cert-renew" ? "证书域名" : "访问路径" }}</dt>
      <dd>
        <code>{{ change?.path || app.path }}</code>
      </dd>
      <template v-if="action !== 'cert-renew'">
        <dt>当前版本</dt>
        <dd>
          <code>{{ change?.current_commit || app.commit || "未提供" }}</code>
        </dd>
        <dt>目标版本</dt>
        <dd>
          <code>{{ target }}</code>
        </dd>
        <template v-if="change">
          <dt>计划操作</dt>
          <dd>{{ change.action }}</dd>
          <dt>计划摘要</dt>
          <dd>
            <code>{{ plan?.sha256 }}</code>
          </dd>
        </template>
      </template>
    </dl>
    <p v-if="action === 'cert-renew'">Caddy 会再次确认续期窗口，签发成功后自动加载新证书。失败时保留原证书。</p>
    <p v-if="action === 'update-self'">将更新平台并重启管理服务，当前会话可能断开。</p>
    <p v-if="change?.action === 'noop'" role="status">当前版本已与目标版本一致。</p>
    <p v-else-if="action === 'update'">
      将切换当前应用版本。服务可能短暂中断，请确认已核对更新计划和可用备份。
    </p>
    <p v-if="action === 'backup' && app.kind === 'compose'">
      备份期间日记会短暂停写，原生校验通过后恢复原运行状态。
    </p>
    <p v-if="action === 'backup' && app.kind === 'static'">
      备份当前静态发布文件，并校验归档的完整性与恢复结果。
    </p>
    <p v-if="action === 'restore'">恢复会替换日记、密码和回收站，执行前会备份当前数据。</p>
    <p v-if="action === 'rollback'">
      切换到上一发行版本。日记会先备份当前数据，数据格式变更需要核对备份恢复记录。
    </p>
    <p v-if="action === 'uninstall'">移除应用、公开入口与登记，保留已有备份及日记数据卷。</p>
    <p v-if="loading" role="status">正在核对远程 commit 与当前登记…</p>
    <div v-if="error" role="alert">
      <p>{{ error }}</p>
      <button class="button" @click="loadPlan"><Icon name="reset" :size="16" />重试读取计划</button>
    </div>
    <form v-if="change?.action !== 'noop'" autocomplete="off" @submit.prevent="submit">
      <label v-if="action === 'restore'"
        >已验证备份目录<input v-model="backup" required autocomplete="off"
      /></label>
      <label
        >输入应用 ID {{ app.id }} 确认作用范围<input
          v-model="confirmation"
          required
          autocomplete="off"
          spellcheck="false"
      /></label>
      <p v-if="isExample" class="muted">本次操作仅作演示，不会连接服务器。</p>
      <label v-else
        >重新输入管理员密码<input v-model="password" type="password" required autocomplete="off"
      /></label>
      <button
        class="button"
        :class="{ danger: action !== 'backup' }"
        type="submit"
        :disabled="!ready"
      >
        <Icon :name="action === 'backup' ? 'archive' : 'alert'" :size="17" />确认{{
          actionLabels[action]
        }}
      </button>
    </form>
  </Modal>
</template>
