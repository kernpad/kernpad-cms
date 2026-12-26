<template>
  <div class="settings-field">
    <div class="sf-label">
      <label>
        {{ field.label }}
        <em v-if="field.required" class="req">*</em>
      </label>
      <span class="key">{{ field.key }}</span>
    </div>
    <div class="sf-control">
      <el-input
        v-if="field.type === 'password'"
        :model-value="modelValue"
        type="password"
        show-password
        autocomplete="new-password"
        :placeholder="field.placeholder || ''"
        :aria-label="field.label || field.key"
        @update:model-value="update"
      />

      <el-input
        v-else-if="field.type === 'textarea'"
        :model-value="modelValue"
        type="textarea"
        :rows="field.rows || 3"
        :placeholder="field.placeholder || ''"
        :aria-label="field.label || field.key"
        @update:model-value="update"
      />

      <el-input-number
        v-else-if="field.type === 'number'"
        :model-value="numberValue"
        :min="field.min == null ? 0 : field.min"
        :max="field.max == null ? 999999 : field.max"
        controls-position="right"
        :aria-label="field.label || field.key"
        @update:model-value="updateNumber"
      />

      <el-switch
        v-else-if="field.type === 'switch'"
        :model-value="modelValue"
        active-value="1"
        inactive-value="0"
        :aria-label="field.label || field.key"
        @update:model-value="update"
      />

      <el-select
        v-else-if="field.type === 'select'"
        :model-value="modelValue"
        style="width: 100%"
        :aria-label="field.label || field.key"
        @update:model-value="update"
      >
        <el-option
          v-for="opt in field.options || []"
          :key="opt.value"
          :label="opt.label"
          :value="opt.value"
        />
      </el-select>

      <div v-else-if="field.type === 'color'" class="color-field">
        <el-color-picker :model-value="modelValue" @update:model-value="update" />
        <el-input :model-value="modelValue" placeholder="#4F46E5" :aria-label="field.label || field.key" @update:model-value="update" />
      </div>

      <div v-else-if="field.type === 'image'" class="image-field" :class="{ 'icon-only': field.uploadOnly }">
        <div class="image-field-row">
          <el-input
            v-if="!field.uploadOnly"
            :model-value="modelValue"
            placeholder="/media/… 或 https://…"
            :aria-label="field.label || field.key"
            @update:model-value="update"
          />
          <el-button @click="emit('pick-image')">{{ modelValue ? (field.replaceLabel || '更换图片') : (field.pickLabel || '选择图片') }}</el-button>
        </div>
        <div v-if="modelValue" class="image-preview">
          <img :src="modelValue" :alt="field.label" />
          <button type="button" @click="update('')">移除</button>
        </div>
      </div>

      <el-input
        v-else
        :model-value="modelValue"
        :placeholder="field.placeholder || ''"
        :aria-label="field.label || field.key"
        @update:model-value="update"
      />

      <div v-if="field.hint" class="sf-hint" v-html="field.hint"></div>
    </div>
  </div>
</template>

<script setup>
import { computed } from 'vue'

const props = defineProps({
  field: { type: Object, required: true },
  modelValue: { type: [String, Number], default: '' }
})
const emit = defineEmits(['update:modelValue', 'pick-image'])

const numberValue = computed(() => {
  const n = Number(props.modelValue)
  return Number.isFinite(n) ? n : 0
})

/** 设置项统一以字符串保存，保证 PUT /settings 的 key→value 结构不变。 */
function update(value) {
  emit('update:modelValue', value == null ? '' : String(value))
}

function updateNumber(value) {
  emit('update:modelValue', String(value ?? 0))
}
</script>

<style scoped>
.req {
  color: #ef4444;
  font-style: normal;
  margin-left: 2px;
}

.color-field {
  display: flex;
  align-items: center;
  gap: 10px;
}

.image-field-row {
  display: flex;
  gap: 8px;
}

.image-field-row .el-input {
  flex: 1;
}

.image-preview {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 10px;
}

.image-preview img {
  max-width: 180px;
  max-height: 90px;
  border-radius: 9px;
  border: 1px solid var(--kp-line-soft, #eef0f7);
  object-fit: cover;
}

.image-field.icon-only .image-preview img {
  max-width: 56px;
  max-height: 56px;
  object-fit: contain;
}

.image-preview button {
  border: none;
  background: none;
  color: var(--kp-muted, #6b7280);
  font-size: 11.5px;
  cursor: pointer;
}

.image-preview button:hover {
  color: #ef4444;
}

@media (max-width: 560px) {
  .image-field-row {
    flex-direction: column;
  }
}
</style>
