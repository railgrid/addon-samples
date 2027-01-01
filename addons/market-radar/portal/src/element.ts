import { createApp, h, shallowRef, type App as VueApp } from 'vue'
import App from './App.vue'
import type { MarketRadarContext } from './context'

export class MarketRadarElement extends HTMLElement {
  private app: VueApp | null = null
  private context = shallowRef<MarketRadarContext | null>(null)

  set railgridContext(value: MarketRadarContext | null) {
    this.context.value = value
  }
  get railgridContext(): MarketRadarContext | null {
    return this.context.value
  }

  connectedCallback(): void {
    if (this.app) return
    this.app = createApp({ render: () => h(App, { ctx: this.context.value }) })
    this.app.mount(this)
  }

  disconnectedCallback(): void {
    this.app?.unmount()
    this.app = null
  }
}
