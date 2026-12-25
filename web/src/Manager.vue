<template>
  <div class="ocp-manager">
    <header class="ocp-manager-head">
      <div>
        <h1>OCP apps</h1>
        <p>Apps installed behind the OCP backend.</p>
      </div>
      <div class="ocp-manager-actions">
        <button class="ocp-btn" :disabled="loading || checking || !!updating" @click="loadApps">
          {{ loading ? 'Refreshing…' : 'Refresh' }}
        </button>
        <button class="ocp-btn" :disabled="loading || checking || !!updating" @click="checkUpdates()">
          {{ checking ? 'Checking…' : 'Check for updates' }}
        </button>
        <button
          v-if="updatableIds.length"
          class="ocp-btn primary"
          :disabled="checking || !!updating"
          @click="updateApps(updatableIds)"
        >
          {{ updating === 'all' ? 'Updating…' : `Update all (${updatableIds.length})` }}
        </button>
      </div>
    </header>

    <div v-if="error" class="ocp-alert error">{{ error }}</div>
    <div v-if="notice" class="ocp-alert">{{ notice }}</div>

    <div v-if="loading" class="ocp-empty">Loading apps…</div>
    <div v-else-if="!apps.length" class="ocp-empty">No OCP apps installed.</div>
    <div v-else class="ocp-table-wrap">
      <table class="ocp-table">
        <thead>
          <tr>
            <th>App</th>
            <th>ID</th>
            <th>Version</th>
            <th>Installed release</th>
            <th>Latest release</th>
            <th>Update status</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="app in apps" :key="app.id">
            <td>
              <div class="ocp-app-name">{{ app.name }}</div>
              <div v-if="app.description" class="ocp-app-desc">{{ app.description }}</div>
            </td>
            <td class="ocp-mono">{{ app.id }}</td>
            <td class="ocp-mono">{{ app.version || '—' }}</td>
            <td class="ocp-mono">{{ app.release || 'local build' }}</td>
            <td class="ocp-mono">{{ app.latest_tag || '—' }}</td>
            <td>
              <span class="ocp-badge" :class="statusClass(app)">{{ statusLabel(app) }}</span>
              <div v-if="app.update_error" class="ocp-row-error">{{ app.update_error }}</div>
            </td>
            <td class="ocp-action-cell">
              <button
                v-if="app.update_available"
                class="ocp-btn primary"
                :disabled="checking || !!updating"
                @click="updateApps([app.id])"
              >
                {{ updating === app.id ? 'Updating…' : 'Update' }}
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <p class="ocp-foot">Updates replace the static app directory and keep a backup of the previous version.</p>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'

interface InstalledApp {
  id: string
  name: string
  version: string
  kind?: string
  description?: string
  entry?: string
  url?: string
  release?: string
  source?: string
  latest_tag?: string
  update_available?: boolean
  update_status?: string
  update_error?: string
}

interface UpdateResult {
  id: string
  status: string
  from?: string
  tag?: string
  error?: string
}

const apps = ref<InstalledApp[]>([])
const loading = ref(false)
const checking = ref(false)
const updating = ref<string | null>(null)
const error = ref('')
const notice = ref('')

const updatableIds = computed(() => apps.value.filter((app) => app.update_available).map((app) => app.id))

function presentStatus(app: InstalledApp): string {
  return app.update_status || 'unknown'
}

function statusClass(app: InstalledApp): string {
  return `status-${presentStatus(app)}`
}

function statusLabel(app: InstalledApp): string {
  switch (presentStatus(app)) {
    case 'available': return 'Update available'
    case 'up-to-date': return 'Up to date'
    case 'local': return 'Local build'
    case 'untracked': return 'No update source'
    case 'error': return 'Check failed'
    default: return 'Not checked'
  }
}

async function readError(res: Response): Promise<string> {
  try {
    const data = await res.json()
    if (data && typeof data.error === 'string') return data.error
  } catch {
  }
  return `Request failed: ${res.status}`
}

async function fetchJSON(url: string, init?: RequestInit): Promise<any> {
  const res = await fetch(url, {
    credentials: 'same-origin',
    headers: { Accept: 'application/json', ...(init?.headers || {}) },
    ...init
  })
  if (!res.ok) throw new Error(await readError(res))
  return await res.json()
}

async function loadApps(): Promise<void> {
  loading.value = true
  error.value = ''
  notice.value = ''
  try {
    const data = await fetchJSON('/ocp/api/apps')
    apps.value = (data.apps || []).map((app: InstalledApp) => ({
      ...app,
      update_status: app.update_status || 'unknown'
    }))
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
}

async function checkUpdates(silent = false): Promise<void> {
  checking.value = true
  error.value = ''
  if (!silent) notice.value = ''
  try {
    const data = await fetchJSON('/ocp/api/updates/check')
    apps.value = data.apps || []
    if (!silent) {
      const available = updatableIds.value.length
      notice.value = available > 0
        ? `Checked ${apps.value.length} apps: ${available} update${available === 1 ? '' : 's'} available.`
        : `Checked ${apps.value.length} apps: everything is up to date.`
    }
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    checking.value = false
  }
}

async function updateApps(ids: string[]): Promise<void> {
  if (!ids.length || updating.value) return
  updating.value = ids.length === 1 ? ids[0] : 'all'
  error.value = ''
  notice.value = ''
  try {
    const data = await fetchJSON('/ocp/api/updates/apply', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ids })
    })
    const results: UpdateResult[] = data.results || []
    const updated = results.filter((r) => r.status === 'updated')
    const failed = results.filter((r) => r.error || r.status === 'error')
    const skipped = results.filter((r) => r.status === 'up-to-date' || r.status === 'skipped-local')
    const parts: string[] = []
    if (updated.length) parts.push(`${updated.length} updated`)
    if (skipped.length) parts.push(`${skipped.length} unchanged`)
    if (failed.length) parts.push(`${failed.length} failed: ${failed.map((r) => `${r.id} (${r.error || r.status})`).join(', ')}`)
    notice.value = parts.join(' · ') || 'Update finished.'
    await loadApps()
    await checkUpdates(true)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    updating.value = null
  }
}

onMounted(() => {
  void loadApps()
})
</script>

<style>
.ocp-manager {
  --ocp-bg: #faf9f5;
  --ocp-panel: #ffffff;
  --ocp-soft: #f3f1ea;
  --ocp-ink: #141413;
  --ocp-ink-2: #5e5d59;
  --ocp-line: #e6e2d7;
  --ocp-accent: #d97757;
  --ocp-accent-strong: #ac4f31;
  --ocp-accent-soft: #f7e6de;
  --ocp-danger: #b32322;
  --ocp-danger-soft: #fbe4e2;
  --ocp-success: #0a7736;
  --ocp-success-soft: #d9f6dd;
  --ocp-warning: #855907;
  --ocp-warning-soft: #f6ecd6;
  min-height: 100%;
  padding: 28px 32px 48px;
  background: var(--ocp-bg);
  color: var(--ocp-ink);
  font-family: 'Fira Sans', -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif;
  font-size: 15px;
  line-height: 1.5;
}
@media (prefers-color-scheme: dark) {
  .ocp-manager {
    --ocp-bg: #1f1e1d;
    --ocp-panel: #262523;
    --ocp-soft: #2c2b28;
    --ocp-ink: #d1cfc5;
    --ocp-ink-2: #9c9a92;
    --ocp-line: #3a3833;
    --ocp-accent: #1a8fe3;
    --ocp-accent-strong: #79c0f2;
    --ocp-accent-soft: #16283a;
    --ocp-danger: #fc9d92;
    --ocp-danger-soft: #4a1e1b;
    --ocp-success: #7fd091;
    --ocp-success-soft: #1e582f;
    --ocp-warning: #e4b572;
    --ocp-warning-soft: #44361f;
  }
}
html[data-color-scheme='dark'] .ocp-manager {
  --ocp-bg: #1f1e1d;
  --ocp-panel: #262523;
  --ocp-soft: #2c2b28;
  --ocp-ink: #d1cfc5;
  --ocp-ink-2: #9c9a92;
  --ocp-line: #3a3833;
  --ocp-accent: #1a8fe3;
  --ocp-accent-strong: #79c0f2;
  --ocp-accent-soft: #16283a;
  --ocp-danger: #fc9d92;
  --ocp-danger-soft: #4a1e1b;
  --ocp-success: #7fd091;
  --ocp-success-soft: #1e582f;
  --ocp-warning: #e4b572;
  --ocp-warning-soft: #44361f;
}
.ocp-manager-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 20px;
  flex-wrap: wrap;
  max-width: 1180px;
  margin: 0 auto 20px;
}
.ocp-manager-head h1 {
  margin: 0 0 4px;
  font-size: 26px;
  font-weight: 700;
  letter-spacing: -0.01em;
}
.ocp-manager-head p {
  margin: 0;
  color: var(--ocp-ink-2);
}
.ocp-manager-actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  align-items: center;
}
.ocp-btn {
  border: 1px solid var(--ocp-line);
  border-radius: 7px;
  background: var(--ocp-panel);
  color: var(--ocp-ink);
  padding: 8px 13px;
  font: inherit;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}
.ocp-btn:hover:not(:disabled) {
  border-color: var(--ocp-accent);
  color: var(--ocp-accent-strong);
}
.ocp-btn.primary {
  border-color: var(--ocp-accent);
  background: var(--ocp-accent);
  color: #141413;
}
.ocp-btn.primary:hover:not(:disabled) {
  background: var(--ocp-accent-strong);
  border-color: var(--ocp-accent-strong);
  color: #fff;
}
.ocp-btn:disabled {
  opacity: 0.55;
  cursor: default;
}
.ocp-alert {
  max-width: 1180px;
  margin: 0 auto 14px;
  padding: 10px 14px;
  border-radius: 8px;
  background: var(--ocp-soft);
  border: 1px solid var(--ocp-line);
  color: var(--ocp-ink);
}
.ocp-alert.error {
  background: var(--ocp-danger-soft);
  border-color: var(--ocp-danger);
  color: var(--ocp-danger);
}
.ocp-empty {
  max-width: 1180px;
  margin: 0 auto;
  padding: 40px 20px;
  text-align: center;
  color: var(--ocp-ink-2);
  border: 1px dashed var(--ocp-line);
  border-radius: 10px;
}
.ocp-table-wrap {
  max-width: 1180px;
  margin: 0 auto;
  overflow-x: auto;
  border: 1px solid var(--ocp-line);
  border-radius: 10px;
  background: var(--ocp-panel);
}
.ocp-table {
  width: 100%;
  border-collapse: collapse;
  min-width: 860px;
}
.ocp-table th,
.ocp-table td {
  text-align: left;
  vertical-align: top;
  padding: 12px 14px;
  border-bottom: 1px solid var(--ocp-line);
}
.ocp-table th {
  font-size: 12px;
  text-transform: uppercase;
  letter-spacing: 0.05em;
  color: var(--ocp-ink-2);
  background: var(--ocp-soft);
  white-space: nowrap;
}
.ocp-table tbody tr:last-child td {
  border-bottom: 0;
}
.ocp-app-name {
  font-weight: 600;
}
.ocp-app-desc {
  margin-top: 2px;
  color: var(--ocp-ink-2);
  font-size: 13px;
}
.ocp-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12px;
  white-space: nowrap;
}
.ocp-badge {
  display: inline-block;
  padding: 3px 8px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
  background: var(--ocp-soft);
  color: var(--ocp-ink-2);
}
.ocp-badge.status-available {
  background: var(--ocp-accent-soft);
  color: var(--ocp-accent-strong);
}
.ocp-badge.status-up-to-date {
  background: var(--ocp-success-soft);
  color: var(--ocp-success);
}
.ocp-badge.status-local {
  background: var(--ocp-warning-soft);
  color: var(--ocp-warning);
}
.ocp-badge.status-error {
  background: var(--ocp-danger-soft);
  color: var(--ocp-danger);
}
.ocp-row-error {
  margin-top: 4px;
  color: var(--ocp-danger);
  font-size: 12px;
  max-width: 260px;
  overflow-wrap: anywhere;
}
.ocp-action-cell {
  width: 1%;
}
.ocp-foot {
  max-width: 1180px;
  margin: 14px auto 0;
  color: var(--ocp-ink-2);
  font-size: 13px;
}
</style>
