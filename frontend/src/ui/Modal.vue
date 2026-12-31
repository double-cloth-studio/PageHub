<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from "vue";
import { gsap } from "gsap";

defineProps<{ label: string; dismissible?: boolean }>();
const emit = defineEmits<{ close: [] }>();
const dialog = ref<HTMLDialogElement>();
const trigger = document.activeElement;
onMounted(() => {
  const element = dialog.value!;
  element.showModal();
  if (element.closest(".portal-motion") || !matchMedia("(prefers-reduced-motion: reduce)").matches)
    gsap.from(element, {
      opacity: 0,
      y: 12,
      duration: 0.24,
      ease: "power3.out",
      clearProps: "opacity,transform",
    });
});
onBeforeUnmount(() => {
  gsap.killTweensOf(dialog.value!);
  dialog.value?.close();
  if (trigger instanceof HTMLElement && trigger.isConnected) trigger.focus({ preventScroll: true });
});
</script>
<template>
  <dialog
    ref="dialog"
    :aria-label="label"
    aria-modal="true"
    @cancel.self.prevent="emit('close')"
    @click.self="dismissible && emit('close')"
  >
    <div class="dialog-body"><slot /></div>
  </dialog>
</template>
