<template>
  <div class="ocp-host">
    <div v-if="!appId" class="ocp-host-message">
      {{ $gettext('No OCP app handles this file type.') }}
    </div>
    <div v-else-if="error" class="ocp-host-message">{{ error }}</div>
    <iframe
      v-if="appId && showFrame"
      :key="resource.id"
      ref="frame"
      class="ocp-host-frame"
      :src="iframeSource"
      :title="appId"
      allow="fullscreen; clipboard-read; clipboard-write; local-fonts"
      allowfullscreen
      @load="onFrameLoad"
    />
    <div v-if="saving" class="ocp-host-saving">{{ $gettext('Saving…') }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, unref, watch } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import type { Resource, SpaceResource } from '@opencloud-eu/web-client'
import { useClientService, useMessages, useUserStore } from '@opencloud-eu/web-pkg'
import type { AppConfigObject } from '@opencloud-eu/web-pkg'
import { useGettext } from 'vue3-gettext'
import { appForExtension } from './apps'
import { blankTemplate } from './templates'

interface OcpFileContext {
  space: SpaceResource
  item: string
}

const props = defineProps<{
  resource: Resource
  space: SpaceResource
  currentFileContext?: OcpFileContext
  applicationConfig?: AppConfigObject
  isReadOnly?: boolean
}>()

const { $gettext } = useGettext()
const clientService = useClientService()
const messages = useMessages()
const userStore = useUserStore()

const frame = ref<HTMLIFrameElement>()
const error = ref('')
const saving = ref(false)
const dirty = ref(false)
const opened = ref(false)
const currentPath = ref(props.resource.path)
const currentName = ref(props.resource.name)

const appId = computed(() => appForExtension(props.resource.extension))
const space = computed(() => props.space ?? props.currentFileContext?.space)
const deferredFrame = computed(() => unref(appId) === 'drawio' || unref(appId) === 'excalidraw')
const showFrame = ref(!unref(deferredFrame))
const drawioReady = ref(false)
let drawioXml = ''
let drawioLoaded = false
let drawioTimer: number | undefined

const EXCALIDRAW_SCENE_KEY = 'ocp:excalidraw:scene'
const EXCALIDRAW_LIGHT_BG = '#ffffff'
const EXCALIDRAW_DARK_BG = '#121212'
const darkScheme = window.matchMedia('(prefers-color-scheme: dark)')
const browserDark = ref(darkScheme.matches)

function backgroundColorLuminance(value: string): number | null {
  const hex = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(value)
  if (!hex) return null
  const raw = hex[1].length === 3 ? hex[1].replace(/(.)/g, '$1$1') : hex[1]
  const r = parseInt(raw.slice(0, 2), 16) / 255
  const g = parseInt(raw.slice(2, 4), 16) / 255
  const b = parseInt(raw.slice(4, 6), 16) / 255
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

function themedExcalidrawAppState(source: Record<string, any> | undefined, dark: boolean): Record<string, any> {
  const appState = { ...(source || {}) }
  const current = typeof appState.viewBackgroundColor === 'string' ? appState.viewBackgroundColor.trim().toLowerCase() : ''
  const luminance = backgroundColorLuminance(current)
  if (luminance === null) {
    appState.viewBackgroundColor = dark ? EXCALIDRAW_DARK_BG : EXCALIDRAW_LIGHT_BG
  } else if (dark && luminance > 0.5) {
    appState.viewBackgroundColor = EXCALIDRAW_DARK_BG
  } else if (!dark && luminance < 0.35) {
    appState.viewBackgroundColor = EXCALIDRAW_LIGHT_BG
  }
  appState.theme = dark ? 'dark' : 'light'
  return appState
}

function updateStoredExcalidrawTheme(dark: boolean) {
  try {
    const raw = localStorage.getItem(EXCALIDRAW_SCENE_KEY)
    if (!raw) return
    const scene = JSON.parse(raw)
    scene.appState = themedExcalidrawAppState(scene.appState, dark)
    localStorage.setItem(EXCALIDRAW_SCENE_KEY, JSON.stringify(scene))
  } catch {
  }
}

function onColorSchemeChange(event: MediaQueryListEvent) {
  if (unref(appId) === 'excalidraw') updateStoredExcalidrawTheme(event.matches)
  browserDark.value = event.matches
}

const iframeSource = computed(() => {
  if (!unref(appId)) return ''
  if (unref(appId) === 'drawio') {
    const url = new URL('/ocp/apps/drawio/', window.location.origin)
    url.searchParams.set('embed', '1')
    url.searchParams.set('proto', 'json')
    url.searchParams.set('spin', '1')
    url.searchParams.set('modified', '1')
    url.searchParams.set('dark', 'auto')
    return url.toString()
  }
  const url = new URL(`/ocp/apps/${unref(appId)}/`, window.location.origin)
  url.searchParams.set('host', 'parent')
  if (unref(appId) === 'excalidraw') {
    url.searchParams.set('theme', browserDark.value ? 'dark' : 'light')
  }
  const author = userStore.user?.displayName || userStore.user?.onPremisesSamAccountName
  if (author) url.searchParams.set('author', author)
  return url.toString()
})

function folderOf(path: string): string {
  const idx = path.lastIndexOf('/')
  return idx > 0 ? path.slice(0, idx) : ''
}

function joinFolder(folder: string, name: string): string {
  return `${folder}/${name}`
}

function postToFrame(payload: Record<string, unknown>, transfer?: Transferable[]) {
  const target = unref(frame)?.contentWindow
  if (!target) return
  target.postMessage(payload, window.location.origin, transfer)
}

function toArrayBuffer(value: unknown): ArrayBuffer {
  if (value instanceof ArrayBuffer) return value
  if (ArrayBuffer.isView(value)) {
    const view = value as ArrayBufferView
    return view.buffer.slice(view.byteOffset, view.byteOffset + view.byteLength) as ArrayBuffer
  }
  return new ArrayBuffer(0)
}

function encodeText(text: string): ArrayBuffer {
  return new TextEncoder().encode(text).buffer as ArrayBuffer
}

function sendDrawio(payload: Record<string, unknown>) {
  const target = unref(frame)?.contentWindow
  if (!target) return
  target.postMessage(JSON.stringify(payload), window.location.origin)
}

function sendDrawioLoad() {
  if (drawioLoaded || !drawioXml) return
  drawioLoaded = true
  sendDrawio({ action: 'load', xml: drawioXml, autosave: 1 })
}

function seedExcalidraw(bytes: ArrayBuffer) {
  try {
    const doc = JSON.parse(new TextDecoder().decode(bytes))
    const scene = {
      elements: Array.isArray(doc.elements) ? doc.elements : [],
      appState: themedExcalidrawAppState(doc.appState, browserDark.value),
      files: doc.files && typeof doc.files === 'object' ? doc.files : {}
    }
    localStorage.setItem(EXCALIDRAW_SCENE_KEY, JSON.stringify(scene))
  } catch {
    localStorage.removeItem(EXCALIDRAW_SCENE_KEY)
  }
}

async function saveExcalidraw() {
  let scene: Record<string, any> = { elements: [], appState: {}, files: {} }
  const raw = localStorage.getItem(EXCALIDRAW_SCENE_KEY)
  if (raw) {
    try {
      scene = JSON.parse(raw)
    } catch {
      scene = { elements: [], appState: {}, files: {} }
    }
  }
  const document = {
    type: 'excalidraw',
    version: 2,
    source: 'ocp',
    elements: Array.isArray(scene.elements) ? scene.elements : [],
    appState: scene.appState && typeof scene.appState === 'object' ? scene.appState : {},
    files: scene.files && typeof scene.files === 'object' ? scene.files : {}
  }
  await saveDocument({ name: currentName.value, bytes: encodeText(JSON.stringify(document)), saveAs: false })
}

function onExcalidrawKeydown(event: KeyboardEvent) {
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
    event.preventDefault()
    event.stopPropagation()
    void saveExcalidraw()
  }
}

function onFrameLoad() {
  if (unref(appId) !== 'excalidraw') return
  unref(frame)?.contentWindow?.addEventListener('keydown', onExcalidrawKeydown, true)
}

function onStorage(event: StorageEvent) {
  if (event.key === EXCALIDRAW_SCENE_KEY && unref(appId) === 'excalidraw' && showFrame.value) {
    dirty.value = true
  }
}

async function saveDrawio(xml: string) {
  if (!xml) return
  await saveDocument({ name: currentName.value, bytes: encodeText(xml), saveAs: false })
  sendDrawio({ action: 'status', message: dirty.value ? 'Error' : 'Saved' })
}

function parseMessageData(raw: unknown): any {
  if (typeof raw === 'string') {
    try {
      return JSON.parse(raw)
    } catch {
      return undefined
    }
  }
  return raw
}

function handleDrawioMessage(raw: unknown) {
  const data = parseMessageData(raw)
  if (!data || typeof data !== 'object') return
  if (data.event === 'init') {
    drawioReady.value = true
    if (drawioXml) sendDrawioLoad()
    return
  }
  if (data.event === 'save') {
    if (drawioTimer) window.clearTimeout(drawioTimer)
    drawioTimer = undefined
    drawioXml = String(data.xml || '')
    void saveDrawio(drawioXml)
    return
  }
  if (data.event === 'autosave') {
    dirty.value = true
    if (drawioTimer) window.clearTimeout(drawioTimer)
    const xml = String(data.xml || '')
    drawioXml = xml
    drawioTimer = window.setTimeout(() => {
      drawioTimer = undefined
      void saveDrawio(xml)
    }, 800)
  }
}

async function openDocument() {
  if (opened.value || !unref(space)) return
  opened.value = true
  try {
    const response = await clientService.webdav.getFileContents(
      unref(space),
      { path: currentPath.value },
      { responseType: 'arraybuffer' }
    )
    let bytes = toArrayBuffer(response.body)
    if (bytes.byteLength === 0) {
      const blank = blankTemplate(props.resource.extension)
      if (blank) {
        bytes = blank
        await clientService.webdav.putFileContents(unref(space), {
          path: currentPath.value,
          content: bytes
        })
      }
    }
    if (unref(appId) === 'excalidraw') {
      seedExcalidraw(bytes)
      showFrame.value = true
      return
    }
    if (unref(appId) === 'drawio') {
      drawioXml = new TextDecoder().decode(bytes)
      showFrame.value = true
      if (drawioReady.value) sendDrawioLoad()
      return
    }
    postToFrame(
      { type: `${unref(appId)}:open`, name: currentName.value, bytes },
      [bytes]
    )
  } catch (e) {
    opened.value = false
    error.value = (e as Error).message || $gettext('Failed to read the file.')
    messages.showErrorMessage({ title: $gettext('Failed to open the file'), desc: error.value })
  }
}

async function saveDocument(data: Record<string, any>) {
  if (!unref(space) || !data?.name) return
  saving.value = true
  const bytes = toArrayBuffer(data.bytes)
  const name = String(data.name)
  const exportCopy = Boolean(data.export)
  const saveAs = Boolean(data.saveAs)
  let destPath = currentPath.value
  let becomesDocument = false
  if (exportCopy) {
    destPath = joinFolder(folderOf(currentPath.value), name)
  } else if (saveAs && name !== currentName.value) {
    destPath = joinFolder(folderOf(currentPath.value), name)
    becomesDocument = true
  }
  try {
    await clientService.webdav.putFileContents(unref(space), {
      path: destPath,
      content: bytes
    })
    if (becomesDocument) {
      currentPath.value = destPath
      currentName.value = name
    }
    dirty.value = false
    if (data.id !== undefined) {
      postToFrame({ type: `${unref(appId)}:saved`, id: data.id })
    }
  } catch (e) {
    const message = (e as Error).message || $gettext('Failed to save the file.')
    messages.showErrorMessage({ title: $gettext('Failed to save the file'), desc: message })
    postToFrame({
      type: `${unref(appId)}:failed`,
      error: message,
      ...(data.id !== undefined ? { id: data.id } : {})
    })
  } finally {
    saving.value = false
  }
}

function onMessage(event: MessageEvent) {
  if (event.origin !== window.location.origin) return
  if (!unref(frame) || event.source !== unref(frame)?.contentWindow) return
  if (unref(appId) === 'drawio') {
    handleDrawioMessage(event.data)
    return
  }
  const data = event.data
  if (!data || typeof data !== 'object' || typeof data.type !== 'string') return
  const prefix = `${unref(appId)}:`
  if (!data.type.startsWith(prefix)) return
  const kind = data.type.slice(prefix.length)
  if (kind === 'ready') {
    postToFrame({ type: `${unref(appId)}:host`, version: '1', export: true, handoff: false })
    void openDocument()
    return
  }
  if (kind === 'save') {
    void saveDocument(data)
    return
  }
  if (kind === 'dirty') {
    dirty.value = Boolean(data.dirty)
    return
  }
  if (kind === 'failed') {
    messages.showErrorMessage({
      title: $gettext('The editor failed'),
      desc: String(data.error || '')
    })
  }
}

function beforeUnload(event: BeforeUnloadEvent) {
  if (!dirty.value) return
  event.preventDefault()
  event.returnValue = ''
}

function installFullscreenShell() {
  document.body.classList.add('ocp-fullscreen-shell')
}

function removeFullscreenShell() {
  document.body.classList.remove('ocp-fullscreen-shell')
}

function resetState() {
  if (drawioTimer) window.clearTimeout(drawioTimer)
  drawioTimer = undefined
  drawioReady.value = false
  drawioXml = ''
  drawioLoaded = false
  showFrame.value = !unref(deferredFrame)
  error.value = ''
  opened.value = false
  dirty.value = false
  currentPath.value = props.resource.path
  currentName.value = props.resource.name
}

watch(() => props.resource.id, resetState)

onBeforeRouteLeave(() => {
  if (!dirty.value) return true
  return window.confirm($gettext('You have unsaved changes. Leave anyway?'))
})

onMounted(() => {
  window.addEventListener('message', onMessage)
  window.addEventListener('beforeunload', beforeUnload)
  window.addEventListener('storage', onStorage)
  darkScheme.addEventListener('change', onColorSchemeChange)
  installFullscreenShell()
  if (deferredFrame.value) void openDocument()
})

onBeforeUnmount(() => {
  window.removeEventListener('message', onMessage)
  window.removeEventListener('beforeunload', beforeUnload)
  window.removeEventListener('storage', onStorage)
  darkScheme.removeEventListener('change', onColorSchemeChange)
  if (drawioTimer) window.clearTimeout(drawioTimer)
  removeFullscreenShell()
})
</script>

<style>
body.ocp-fullscreen-shell #web-content-header {
  display: none;
}
body.ocp-fullscreen-shell #web-content-main {
  padding: 0;
}
body.ocp-fullscreen-shell #web-content-main .app-container {
  border-radius: 0;
}
body.ocp-fullscreen-shell .app-content {
  border: 0;
  border-radius: 0;
}
body.ocp-fullscreen-shell #ocp {
  border-radius: 0;
}
</style>

<style scoped>
.ocp-host {
  position: relative;
  width: 100%;
  height: 100%;
  min-height: 0;
}
.ocp-host-frame {
  display: block;
  width: 100%;
  height: 100%;
  border: 0;
}
.ocp-host-message {
  padding: 2rem;
}
.ocp-host-saving {
  position: absolute;
  right: 1rem;
  bottom: 1rem;
  padding: 0.25rem 0.75rem;
  border-radius: 0.25rem;
  background: rgba(0, 0, 0, 0.7);
  color: #fff;
  font-size: 0.875rem;
}
</style>
