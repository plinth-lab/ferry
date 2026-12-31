import { ref } from 'vue'
import { api } from '../api/ferry'

export const sharedStatus = ref<any>(null)
export const sharedOnline = ref(true)

let inflight: Promise<any> | null = null

export async function refreshSharedStatus(): Promise<any> {
  if (inflight) return inflight
  inflight = (async () => {
    try {
      const data = await api<any>('/api/status')
      sharedStatus.value = data
      sharedOnline.value = true
      return data
    } catch {
      sharedOnline.value = false
      return sharedStatus.value
    } finally {
      inflight = null
    }
  })()
  return inflight
}

export function patchSharedSettings(partial: Record<string, any>) {
  if (!sharedStatus.value) return
  sharedStatus.value = {
    ...sharedStatus.value,
    settings: {
      ...(sharedStatus.value.settings || {}),
      ...partial,
    },
  }
}

export function patchSharedEngine(partial: Record<string, any>) {
  if (!sharedStatus.value) return
  sharedStatus.value = {
    ...sharedStatus.value,
    engine: {
      ...(sharedStatus.value.engine || {}),
      ...partial,
    },
  }
}
