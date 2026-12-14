import { createHttpApi } from './http'
import type { GameApi } from './types'

const url = import.meta.env.VITE_API_URL as string | undefined

export const usingMock = !url

/**
 * The in-browser demo backend, loaded on demand (it is never bundled when VITE_API_URL is set).
 * Calls made before it arrives wait for it; subscriptions attach as soon as it is ready and
 * can be cancelled before that. (No top-level await: Safari 14 and older Chrome can't run it.)
 */
function lazyMock(): GameApi {
  let real: GameApi | null = null
  const ready = import('./mock').then(m => { real = m.mockApi })
  type Fn = (...args: unknown[]) => unknown
  const call = (key: keyof GameApi, args: unknown[]) => (real![key] as Fn)(...args)
  return new Proxy({} as GameApi, {
    get(_, key: keyof GameApi) {
      return (...args: unknown[]) => {
        if (real) return call(key, args)
        if (String(key).startsWith('subscribe')) {
          let off: (() => void) | undefined
          let cancelled = false
          ready.then(() => { if (!cancelled) off = call(key, args) as () => void },
            e => console.error('Demo backend failed to load', e))
          return () => { cancelled = true; off?.() }
        }
        return ready.then(() => call(key, args))
      }
    },
  })
}

export const api: GameApi = url ? createHttpApi(url) : lazyMock()

export * from './types'
