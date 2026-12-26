<template>
  <div class="passkey-page">
    <header class="page-head">
      <div>
        <h1>Passkey 登录</h1>
        <p>用指纹、面容或系统 PIN 登录后台，凭据只保存在这台设备。</p>
      </div>
      <el-button type="primary" :loading="busy" @click="add">添加 Passkey</el-button>
    </header>

    <el-card shadow="never">
      <el-empty v-if="!items.length" description="还没有 Passkey，添加后可使用指纹/面容登录" />
      <el-table v-else :data="items">
        <el-table-column prop="name" label="名称" min-width="180" />
        <el-table-column label="创建时间" width="180">
          <template #default="{ row }">{{ fmt(row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="最近使用" width="180">
          <template #default="{ row }">{{ row.last_used_at ? fmt(row.last_used_at) : '—' }}</template>
        </el-table-column>
        <el-table-column label="操作" width="120">
          <template #default="{ row }">
            <el-button link type="danger" @click="remove(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api } from '../api'

const items = ref([])
const busy = ref(false)

function b64uToBuf(v) {
  const s = String(v).replace(/-/g, '+').replace(/_/g, '/')
  return Uint8Array.from(atob(s), (c) => c.charCodeAt(0))
}
function bufToB64u(buf) {
  const bytes = new Uint8Array(buf)
  let str = ''
  for (const b of bytes) str += String.fromCharCode(b)
  return btoa(str).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}
function fmt(v) {
  if (!v) return '—'
  return new Date(v).toLocaleString('zh-CN', { hour12: false })
}

async function load() {
  const data = await api.get('/auth/passkeys')
  items.value = data.items || []
}

async function add() {
  if (!window.PublicKeyCredential) {
    ElMessage.error('当前浏览器不支持 Passkey')
    return
  }
  busy.value = true
  try {
    const begin = await fetch('/api/v1/auth/passkey/register/begin', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': localStorage.getItem('kp_csrf') || '' },
      body: '{}'
    })
    if (!begin.ok) throw new Error((await begin.json()).error?.message || 'begin failed')
    const data = await begin.json()
    const opts = data.publicKey
    opts.challenge = b64uToBuf(opts.challenge)
    opts.user.id = b64uToBuf(opts.user.id)
    if (opts.excludeCredentials) {
      opts.excludeCredentials = opts.excludeCredentials.map((c) => ({ ...c, id: b64uToBuf(c.id) }))
    }
    const cred = await navigator.credentials.create({ publicKey: opts })
    const payload = {
      id: cred.id,
      rawId: bufToB64u(cred.rawId),
      type: cred.type,
      name: `Passkey ${new Date().toLocaleDateString('zh-CN')}`,
      response: {
        clientDataJSON: bufToB64u(cred.response.clientDataJSON),
        attestationObject: bufToB64u(cred.response.attestationObject)
      }
    }
    const finish = await fetch('/api/v1/auth/passkey/register/finish?name=' + encodeURIComponent(payload.name), {
      method: 'POST',
      credentials: 'same-origin',
      headers: {
        'Content-Type': 'application/json',
        'X-CSRF-Token': localStorage.getItem('kp_csrf') || '',
        'X-Passkey-Flow': data.flow
      },
      body: JSON.stringify(payload)
    })
    if (!finish.ok) throw new Error((await finish.json()).error?.message || 'finish failed')
    ElMessage.success('Passkey 已添加')
    await load()
  } catch (e) {
    ElMessage.error(e.message || '添加失败')
  } finally {
    busy.value = false
  }
}

async function remove(row) {
  await ElMessageBox.confirm(`删除 Passkey「${row.name}」？`, '删除确认', { type: 'warning' })
  await api.del('/auth/passkeys/' + row.id)
  ElMessage.success('已删除')
  await load()
}

onMounted(load)
</script>
