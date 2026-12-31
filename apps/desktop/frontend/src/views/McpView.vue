<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { NButton, NTag, useMessage } from 'naive-ui'
import { CheckCircle2, Copy, Play } from 'lucide-vue-next'
import { api } from '../api/ferry'

const msg = useMessage()
const info = ref<any>(null)
const testing = ref(false)
const testResult = ref('')
const modeTab = ref<'http' | 'stdio'>('http')

const mcpHttpURL = computed(() => 'http:' + '//127.0.0.1:19090/mcp')

const snippet = computed(() => {
  if (modeTab.value === 'http') {
    return JSON.stringify(
      {
        mcpServers: {
          ferry: {
            url: mcpHttpURL.value,
          },
        },
      },
      null,
      2
    )
  }
  return JSON.stringify(
    {
      mcpServers: {
        ferry: {
          command: '/Users/shuizhou/.local/ferry/bin/ferry',
          args: ['mcp'],
        },
      },
    },
    null,
    2
  )
})

async function loadMcp() {
  try {
    info.value = await api<any>('/mcp')
  } catch (e: any) {
    msg.error('读取 MCP 状态失败: ' + e.message)
  }
}

async function copySnippet() {
  try {
    await navigator.clipboard.writeText(snippet.value)
    msg.success('已复制 MCP 配置片段')
  } catch {
    msg.error('复制失败')
  }
}

async function runSelfTest() {
  testing.value = true
  try {
    const res = await api<any>('/mcp', {
      method: 'POST',
      body: JSON.stringify({
        jsonrpc: '2.0',
        id: 1,
        method: 'tools/call',
        params: { name: 'ferry_status', arguments: {} },
      }),
    })
    const txt = res?.result?.content?.[0]?.text || JSON.stringify(res, null, 2)
    testResult.value = txt
    msg.success('MCP JSON-RPC 实测通过')
  } catch (e: any) {
    msg.error('MCP 测试失败: ' + e.message)
  } finally {
    testing.value = false
  }
}

onMounted(loadMcp)
</script>

<template>
  <div class="page-stack">
    <div class="card">
      <div class="card-head">
        <div>
          <div class="card-title">Ferry 内置 MCP Server（供 AI 与同事直接操盘代理与抓包）</div>
          <div class="muted" style="margin-top: 3px">
            支持 Streamable HTTP (<span class="mono">{{ mcpHttpURL }}</span>) 与 stdio (<span class="mono">ferry mcp</span>)
          </div>
        </div>
        <div class="row-gap">
          <NTag type="success" size="small" :bordered="false">
            <template #icon><CheckCircle2 :size="13" /></template>
            {{ info?.tools_count || 14 }} 个内置工具就绪
          </NTag>
          <NButton size="small" type="primary" :loading="testing" @click="runSelfTest">
            <template #icon><Play :size="13" /></template>
            测试调用
          </NButton>
        </div>
      </div>

      <div class="row-gap" style="justify-content: space-between">
        <div class="seg-group">
          <button class="seg-btn" :class="{ active: modeTab === 'http' }" @click="modeTab = 'http'">HTTP 直连（推荐）</button>
          <button class="seg-btn" :class="{ active: modeTab === 'stdio' }" @click="modeTab = 'stdio'">CLI stdio 桥接</button>
        </div>
        <NButton size="tiny" secondary @click="copySnippet">
          <template #icon><Copy :size="12" /></template>
          一键复制配置
        </NButton>
      </div>

      <pre class="code-box">{{ snippet }}</pre>

      <div v-if="testResult">
        <div class="muted" style="margin-bottom:4px">ferry_status 返回结果：</div>
        <pre class="code-box">{{ testResult }}</pre>
      </div>
    </div>

    <div class="card">
      <div class="card-title">可用 MCP 工具清单</div>
      <div class="tool-grid">
        <div v-for="t in (info?.tools || [])" :key="t.name" class="tool-card">
          <div class="mono tool-name">{{ t.name }}</div>
          <div class="muted">{{ t.description }}</div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.page-stack { display: flex; flex-direction: column; gap: 12px; }
.card {
  padding: 14px 16px; border-radius: 10px;
  background: var(--native-surface); border: 1px solid var(--native-border);
  display: flex; flex-direction: column; gap: 10px;
}
.card-head { display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; }
.card-title { font-weight: 700; font-size: 13.5px; }
.row-gap { display: flex; align-items: center; gap: 8px; }
.muted { font-size: 12px; color: var(--native-muted); }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; }
.seg-group { display: inline-flex; gap: 3px; padding: 2px; border-radius: 7px; background: var(--native-surface-subtle); border: 1px solid var(--native-border); }
.seg-btn {
  border: none; background: transparent; color: var(--native-muted);
  border-radius: 5px; padding: 4px 10px; font-size: 12px; font-weight: 600; cursor: pointer; font-family: inherit;
}
.seg-btn.active { background: var(--native-accent); color: #fff; }
.code-box {
  margin: 0; padding: 10px 12px; border-radius: 8px; font-size: 12px; line-height: 1.5;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace; white-space: pre-wrap; max-height: 220px; overflow-y: auto;
}
.tool-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(290px, 1fr)); gap: 8px; }
.tool-card {
  padding: 9px 11px; border-radius: 8px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
  display: flex; flex-direction: column; gap: 4px;
}
.tool-name { font-weight: 700; color: var(--native-accent); }
</style>
