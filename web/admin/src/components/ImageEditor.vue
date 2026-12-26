<template>
  <div class="ie-root">
    <div class="ie-stage-wrap">
      <div
        ref="stageRef"
        class="ie-stage"
        :class="{ dragging }"
        @pointermove="onPointerMove"
        @pointerup="onPointerUp"
        @pointerleave="onPointerUp"
      >
        <img ref="imgRef" :src="src" class="ie-image" alt="待编辑图片" draggable="false" @load="onImageLoad" @error="imgError = true" />
        <div v-if="naturalW && naturalH" class="ie-crop" :style="cropStyle" @pointerdown.stop.prevent="startDrag('move', $event)">
          <i class="ie-handle ie-nw" data-handle="nw" @pointerdown.stop.prevent="startDrag('nw', $event)"></i>
          <i class="ie-handle ie-ne" data-handle="ne" @pointerdown.stop.prevent="startDrag('ne', $event)"></i>
          <i class="ie-handle ie-sw" data-handle="sw" @pointerdown.stop.prevent="startDrag('sw', $event)"></i>
          <i class="ie-handle ie-se" data-handle="se" @pointerdown.stop.prevent="startDrag('se', $event)"></i>
        </div>
      </div>
      <div v-if="imgError" class="ie-error">图片加载失败，无法编辑。</div>
    </div>

    <div class="ie-controls">
      <div class="ie-section">
        <div class="ie-label">裁剪比例</div>
        <div class="ie-chips">
          <button v-for="a in aspects" :key="a.value" type="button" class="ie-chip" :class="{ active: aspect === a.value }" @click="setAspect(a.value)">{{ a.label }}</button>
        </div>
        <div class="ie-dim">{{ cropPixels }}</div>
      </div>

      <div class="ie-section">
        <div class="ie-label">文字水印</div>
        <el-input v-model="watermark" maxlength="120" placeholder="留空则不加文字水印" />
        <div class="ie-row">
          <el-select v-model="position" class="ie-grow">
            <el-option label="右下角" value="bottom-right" />
            <el-option label="左下角" value="bottom-left" />
            <el-option label="右上角" value="top-right" />
            <el-option label="左上角" value="top-left" />
            <el-option label="居中" value="center" />
          </el-select>
          <el-select v-model="format" class="ie-grow">
            <el-option label="JPEG" value="image/jpeg" />
            <el-option label="PNG" value="image/png" />
            <el-option label="WebP" value="image/webp" />
          </el-select>
        </div>
        <div class="ie-slider-row">
          <span>字号</span>
          <el-slider v-model="fontScale" :min="2" :max="16" :step="1" />
          <b>{{ fontScale }}%</b>
        </div>
        <div class="ie-slider-row">
          <span>不透明度</span>
          <el-slider v-model="opacity" :min="20" :max="100" :step="5" />
          <b>{{ opacity }}%</b>
        </div>
        <div v-if="format !== 'image/png'" class="ie-slider-row">
          <span>输出质量</span>
          <el-slider v-model="quality" :min="50" :max="100" :step="5" />
          <b>{{ quality }}%</b>
        </div>
      </div>

      <div class="ie-section">
        <div class="ie-label">保存为新文件</div>
        <el-input v-model="outName" maxlength="160" placeholder="文件名（不含扩展名）" />
        <div class="ie-note">编辑结果会作为新媒体保存，不会覆盖原图；原始文件仍然保留。</div>
      </div>

      <div class="ie-actions">
        <el-button @click="emit('cancel')">取消</el-button>
        <el-button :loading="saving" type="primary" :disabled="!naturalW || imgError" @click="save">保存为新媒体</el-button>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { uploadMediaFile } from '../media-upload'

const props = defineProps({
  src: { type: String, default: '' },
  filename: { type: String, default: '' }
})
const emit = defineEmits(['saved', 'cancel'])

const stageRef = ref(null)
const imgRef = ref(null)
const naturalW = ref(0)
const naturalH = ref(0)
const imgError = ref(false)
const dragging = ref(false)
const saving = ref(false)
const aspect = ref('')
const watermark = ref('')
const position = ref('bottom-right')
const fontScale = ref(5)
const opacity = ref(70)
const quality = ref(90)
const format = ref('image/jpeg')
const outName = ref('')
const crop = reactive({ x: 0, y: 0, w: 1, h: 1 })
let dragState = null

const aspects = [
  { label: '自由', value: '' },
  { label: '1:1', value: '1:1' },
  { label: '4:3', value: '4:3' },
  { label: '16:9', value: '16:9' },
  { label: '3:4', value: '3:4' },
  { label: '原图', value: 'orig' }
]

function ratioValue(value) {
  if (!value || value === 'orig' || !naturalW.value) return 0
  const [a, b] = value.split(':').map(Number)
  return a / b
}

const cropStyle = computed(() => ({
  left: `${crop.x * 100}%`,
  top: `${crop.y * 100}%`,
  width: `${crop.w * 100}%`,
  height: `${crop.h * 100}%`
}))

const cropPixels = computed(() => {
  if (!naturalW.value) return ''
  return `裁剪区域约 ${Math.round(crop.w * naturalW.value)} × ${Math.round(crop.h * naturalH.value)} px`
})

function baseName() {
  const raw = (props.filename || 'image').replace(/\.[^.]+$/, '')
  return raw.replace(/[\\/:*?"<>|]+/g, '-').slice(0, 120) || 'image'
}

function extFor(mime) {
  return mime === 'image/png' ? 'png' : mime === 'image/webp' ? 'webp' : 'jpg'
}

function resetEditor() {
  imgError.value = false
  naturalW.value = 0
  naturalH.value = 0
  aspect.value = ''
  crop.x = 0; crop.y = 0; crop.w = 1; crop.h = 1
  watermark.value = ''
  position.value = 'bottom-right'
  fontScale.value = 5
  opacity.value = 70
  quality.value = 90
  format.value = 'image/jpeg'
  outName.value = `${baseName()}-edited`
  dragState = null
  dragging.value = false
}

function onImageLoad() {
  const img = imgRef.value
  if (!img) return
  naturalW.value = img.naturalWidth || 1
  naturalH.value = img.naturalHeight || 1
  imgError.value = false
  crop.x = 0; crop.y = 0; crop.w = 1; crop.h = 1
  outName.value = `${baseName()}-edited`
}

function setAspect(value) {
  aspect.value = value
  if (!value || !naturalW.value) {
    crop.x = 0; crop.y = 0; crop.w = 1; crop.h = 1
    return
  }
  if (value === 'orig') {
    crop.x = 0; crop.y = 0; crop.w = 1; crop.h = 1
    return
  }
  const r = ratioValue(value)
  // 归一化宽高比（按原图像素比例换算）
  let w = 0.86
  let h = (w * naturalW.value) / (r * naturalH.value)
  if (h > 0.86) {
    h = 0.86
    w = (h * r * naturalH.value) / naturalW.value
  }
  crop.w = Math.max(0.05, Math.min(1, w))
  crop.h = Math.max(0.05, Math.min(1, h))
  crop.x = (1 - crop.w) / 2
  crop.y = (1 - crop.h) / 2
}

function clamp(v, min, max) { return Math.max(min, Math.min(max, v)) }

function startDrag(mode, event) {
  if (!naturalW.value || imgError.value) return
  const rect = stageRef.value.getBoundingClientRect()
  if (!rect.width || !rect.height) return
  dragState = {
    mode,
    startX: event.clientX,
    startY: event.clientY,
    rect,
    orig: { x: crop.x, y: crop.y, w: crop.w, h: crop.h },
    pointerId: event.pointerId
  }
  dragging.value = true
  try { stageRef.value.setPointerCapture(event.pointerId) } catch { /* ignore */ }
}

function onPointerMove(event) {
  if (!dragState) return
  const { mode, startX, startY, rect, orig } = dragState
  const dx = (event.clientX - startX) / rect.width
  const dy = (event.clientY - startY) / rect.height
  const min = 0.04
  if (mode === 'move') {
    crop.x = clamp(orig.x + dx, 0, 1 - orig.w)
    crop.y = clamp(orig.y + dy, 0, 1 - orig.h)
    return
  }
  const r = ratioValue(aspect.value)
  if (!r) {
    let left = orig.x, top = orig.y, right = orig.x + orig.w, bottom = orig.y + orig.h
    if (mode.includes('w')) left = clamp(orig.x + dx, 0, right - min)
    if (mode.includes('e')) right = clamp(right + dx, left + min, 1)
    if (mode.includes('n')) top = clamp(orig.y + dy, 0, bottom - min)
    if (mode.includes('s')) bottom = clamp(bottom + dy, top + min, 1)
    crop.x = left; crop.y = top; crop.w = right - left; crop.h = bottom - top
    return
  }
  const fixedX = mode.includes('w') ? orig.x + orig.w : orig.x
  const fixedY = mode.includes('n') ? orig.y + orig.h : orig.y
  const movingX = mode.includes('w') ? orig.x + dx : orig.x + orig.w + dx
  const availW = mode.includes('w') ? fixedX : 1 - fixedX
  const availH = mode.includes('n') ? fixedY : 1 - fixedY
  let w = Math.abs(movingX - fixedX)
  // 像素宽高比 r：h_norm = w_norm * naturalW / (r * naturalH)
  let h = (w * naturalW.value) / (r * naturalH.value)
  if (h > availH) { h = availH; w = (h * r * naturalH.value) / naturalW.value }
  if (w > availW) { w = availW; h = (w * naturalW.value) / (r * naturalH.value) }
  w = Math.max(min, w)
  h = Math.max(min, h)
  crop.w = w
  crop.h = h
  crop.x = mode.includes('w') ? fixedX - w : fixedX
  crop.y = mode.includes('n') ? fixedY - h : fixedY
}

function onPointerUp() {
  if (!dragState) return
  try { stageRef.value.releasePointerCapture(dragState.pointerId) } catch { /* ignore */ }
  dragState = null
  dragging.value = false
}

function drawWatermark(ctx, w, h) {
  const text = watermark.value.trim()
  if (!text) return
  const fontPx = Math.max(12, Math.round(Math.min(w, h) * (Number(fontScale.value) / 100)))
  const lines = text.split(/\r?\n/).slice(0, 6)
  ctx.save()
  ctx.font = `600 ${fontPx}px "PingFang SC", "Microsoft YaHei", "Segoe UI", sans-serif`
  ctx.textBaseline = 'top'
  ctx.globalAlpha = clamp(Number(opacity.value) / 100, 0.2, 1)
  const lineH = Math.round(fontPx * 1.25)
  const pad = Math.max(8, Math.round(Math.min(w, h) * 0.03))
  const widths = lines.map((l) => ctx.measureText(l).width)
  const maxW = Math.max(...widths)
  const blockH = lineH * lines.length
  let x = pad
  let y = pad
  let align = 'left'
  if (position.value === 'bottom-right') { x = w - pad - maxW; y = h - pad - blockH }
  else if (position.value === 'bottom-left') { x = pad; y = h - pad - blockH }
  else if (position.value === 'top-right') { x = w - pad - maxW; y = pad }
  else if (position.value === 'center') { x = (w - maxW) / 2; y = (h - blockH) / 2; align = 'left' }
  ctx.strokeStyle = 'rgba(0,0,0,0.6)'
  ctx.lineWidth = Math.max(1, fontPx * 0.09)
  ctx.fillStyle = '#ffffff'
  ctx.lineJoin = 'round'
  lines.forEach((line, i) => {
    const tx = align === 'left' ? x : x
    const ty = y + i * lineH
    ctx.strokeText(line, tx, ty)
    ctx.fillText(line, tx, ty)
  })
  ctx.restore()
}

async function save() {
  if (!naturalW.value || !imgRef.value) return
  saving.value = true
  try {
    const sx = Math.round(crop.x * naturalW.value)
    const sy = Math.round(crop.y * naturalH.value)
    const sw = Math.max(1, Math.round(crop.w * naturalW.value))
    const sh = Math.max(1, Math.round(crop.h * naturalH.value))
    const maxDim = 2048
    const scale = Math.min(1, maxDim / Math.max(sw, sh))
    const outW = Math.max(1, Math.round(sw * scale))
    const outH = Math.max(1, Math.round(sh * scale))
    const canvas = document.createElement('canvas')
    canvas.width = outW
    canvas.height = outH
    const ctx = canvas.getContext('2d')
    if (!ctx) throw new Error('浏览器不支持画布导出')
    if (format.value === 'image/jpeg') {
      ctx.fillStyle = '#ffffff'
      ctx.fillRect(0, 0, outW, outH)
    }
    ctx.drawImage(imgRef.value, sx, sy, sw, sh, 0, 0, outW, outH)
    drawWatermark(ctx, outW, outH)
    const mime = format.value
    const blob = await new Promise((resolve, reject) => {
      try {
        canvas.toBlob((b) => b ? resolve(b) : reject(new Error('图片导出失败')), mime, Number(quality.value) / 100)
      } catch (err) { reject(err) }
    })
    const ext = extFor(mime)
    const name = `${(outName.value || baseName()).replace(/[\\/:*?"<>|]+/g, '-')}.${ext}`
    const file = new File([blob], name, { type: mime })
    const media = await uploadMediaFile(file)
    ElMessage.success('图片已裁剪并保存为新媒体')
    emit('saved', media || {})
  } catch (err) {
    const msg = (err && err.message) || '图片保存失败'
    ElMessage.error(msg)
  } finally {
    saving.value = false
  }
}

watch(() => props.src, () => {
  resetEditor()
  if (imgRef.value && imgRef.value.complete) onImageLoad()
}, { immediate: true })

onBeforeUnmount(() => { dragState = null })
</script>

<style scoped>
.ie-root { display: flex; gap: 18px; align-items: flex-start; }
.ie-stage-wrap {
  flex: 1 1 520px;
  min-width: 0;
  max-height: 64vh;
  overflow: auto;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 12px;
  padding: 10px;
  background: var(--el-fill-color-light);
}
.ie-stage {
  position: relative;
  display: inline-block;
  max-width: 100%;
  overflow: hidden;
  line-height: 0;
  user-select: none;
  touch-action: none;
  cursor: default;
}
.ie-image { display: block; max-width: 100%; height: auto; pointer-events: none; }
.ie-crop {
  position: absolute;
  border: 2px solid #fff;
  box-shadow: 0 0 0 9999px rgba(0, 0, 0, 0.48);
  cursor: move;
  touch-action: none;
}
.ie-handle {
  position: absolute;
  width: 14px;
  height: 14px;
  border: 2px solid #fff;
  border-radius: 50%;
  background: var(--el-color-primary);
  transform: translate(-50%, -50%);
  touch-action: none;
}
.ie-nw { left: 0; top: 0; cursor: nwse-resize; }
.ie-ne { left: 100%; top: 0; cursor: nesw-resize; }
.ie-sw { left: 0; top: 100%; cursor: nesw-resize; }
.ie-se { left: 100%; top: 100%; cursor: nwse-resize; }
.ie-error { padding: 20px; text-align: center; color: var(--el-color-danger); font-size: 13px; }
.ie-controls { flex: 0 0 300px; display: flex; flex-direction: column; gap: 14px; }
.ie-section { display: flex; flex-direction: column; gap: 8px; }
.ie-label { font-size: 12px; font-weight: 600; color: var(--el-text-color-regular); }
.ie-chips { display: flex; flex-wrap: wrap; gap: 6px; }
.ie-chip {
  border: 1px solid var(--el-border-color);
  background: transparent;
  color: var(--el-text-color-regular);
  border-radius: 8px;
  padding: 5px 10px;
  font-size: 12px;
  cursor: pointer;
}
.ie-chip.active { border-color: var(--el-color-primary); color: var(--el-color-primary); background: var(--el-color-primary-light-9); }
.ie-dim { font-size: 12px; color: var(--el-text-color-secondary); }
.ie-row { display: flex; gap: 8px; }
.ie-grow { flex: 1; min-width: 0; }
.ie-slider-row { display: grid; grid-template-columns: 64px 1fr 42px; align-items: center; gap: 8px; font-size: 12px; color: var(--el-text-color-secondary); }
.ie-slider-row b { text-align: right; font-weight: 500; }
.ie-note { font-size: 12px; line-height: 1.5; color: var(--el-text-color-secondary); }
.ie-actions { display: flex; justify-content: flex-end; gap: 8px; padding-top: 4px; }
@media (max-width: 900px) {
  .ie-root { flex-direction: column; }
  .ie-controls { flex: none; width: 100%; }
}
</style>
