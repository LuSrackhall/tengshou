<script setup lang="ts">
// 应用内选图弹窗（issue #243）：点击「导入公章图片」后先显示本弹窗，
// 由用户在弹窗内主动选择图片或拖拽图片，再与 SealImportModal 串行切换。
// 同一时刻只保留一个 role="dialog"，避免 headless / 用户视角评审下
// 原生文件对话框不可观测导致按钮看起来「无响应」。
import { onBeforeUnmount, onMounted, ref } from "vue";
import { toast } from "../../bridge/app";

defineProps<{ accept: string }>();

const emit = defineEmits<{
  select: [file: File | undefined];
  close: [];
  choose: [];
}>();

const fileInput = ref<HTMLInputElement | null>(null);

function onKeydown(event: KeyboardEvent): void {
  if (event.key === "Escape") {
    emit("close");
  }
}

function emitFile(file: File | undefined): void {
  emit("select", file);
  if (fileInput.value) {
    fileInput.value.value = "";
  }
}

function onChange(event: Event): void {
  const file = (event.target as HTMLInputElement).files?.[0];
  emitFile(file);
}

function onDrop(event: DragEvent): void {
  const file = event.dataTransfer?.files?.[0];
  emitFile(file);
}

function openFilePicker(): void {
  emit("choose");
  const input = fileInput.value;
  if (!input) {
    toast("文件选择入口不可用，请刷新页面重试", true);
    return;
  }
  input.value = "";
  // 必须在点击处理器同步栈内触发，部分浏览器会拒绝异步 input.click()。
  input.click();
}

onMounted(() => {
  document.addEventListener("keydown", onKeydown);
});

onBeforeUnmount(() => {
  document.removeEventListener("keydown", onKeydown);
});
</script>

<template>
  <Teleport to="body">
    <div class="modal-backdrop">
      <div id="sealPickerDialog" class="modal" role="dialog" aria-modal="true">
        <div class="modal-head">
          <h2>选择公章图片</h2>
          <button type="button" class="close" aria-label="关闭" @click="emit('close')">×</button>
        </div>
        <div class="modal-body">
          <p class="hint">请选择 PNG / JPG 格式的公章图片（最大 12MB），也可直接拖拽图片到下方区域。</p>
          <div
            class="drop-zone"
            data-action="drop-zone"
            @click="openFilePicker"
            @dragover.prevent
            @drop.prevent="onDrop"
          >PNG / JPG，最大 12MB，可拖拽图片到此处</div>
          <button type="button" class="primary choose-btn" data-action="choose-file" @click="openFilePicker">
            选择图片文件
          </button>
          <input
            id="sealImportFileInput"
            ref="fileInput"
            type="file"
            :accept="accept"
            class="sr-only"
            @change="onChange"
          >
        </div>
        <div class="modal-foot">
          <button type="button" @click="emit('close')">取消</button>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.drop-zone {
  margin: 12px 0;
  padding: 28px 18px;
  border: 1px dashed var(--line);
  border-radius: 12px;
  background: var(--accent-soft);
  text-align: center;
  cursor: pointer;
}
.choose-btn {
  display: block;
  margin: 0 auto;
}
.sr-only {
  position: absolute;
  width: 1px;
  height: 1px;
  padding: 0;
  margin: -1px;
  overflow: hidden;
  clip: rect(0, 0, 0, 0);
  white-space: nowrap;
  border: 0;
}
</style>
